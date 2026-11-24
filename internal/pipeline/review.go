package pipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"openace/internal/store"
)

// MaxReviewBytes is the largest review.json the engine reads.
const MaxReviewBytes = 256 << 10

// reviewerRole is the role whose tasks are review tasks (see Column).
const reviewerRole = "reviewer"

// reviewFile is the review's path in the production folder.
const reviewFile = "review.json"

// Review is a parsed review.json.
type Review struct {
	Decision string         `json:"decision"`
	Scores   map[string]int `json:"scores"`
	Issues   []ReviewIssue  `json:"issues"`
}

// ReviewIssue is one problem the Reviewer found, for the role that must fix it.
type ReviewIssue struct {
	Role    string `json:"role"`
	Target  string `json:"target"`
	Problem string `json:"problem"`
	Fix     string `json:"fix"`
}

// reviewScores are the scores every review must give, in this order.
var reviewScores = []string{"isi", "visual", "teknis"}

// ParseReview validates a review.json. roles holds the roles that have a task
// in the production, reviewer excluded. Error messages read after
// "review.json tidak sah: ".
func ParseReview(data []byte, roles map[string]bool) (Review, error) {
	if len(data) > MaxReviewBytes {
		return Review{}, errors.New("file lebih dari 256 KiB")
	}
	var raw struct {
		Decision string                     `json:"decision"`
		Scores   map[string]json.RawMessage `json:"scores"`
		Issues   []ReviewIssue              `json:"issues"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			if te.Field == "" {
				return Review{}, errors.New("isi file salah: harus objek JSON")
			}
			return Review{}, fmt.Errorf("field %s salah jenis", te.Field)
		}
		return Review{}, errors.New("JSON rusak")
	}
	if raw.Decision != "lolos" && raw.Decision != "revisi" {
		return Review{}, errors.New(`decision harus "lolos" atau "revisi"`)
	}
	rv := Review{Decision: raw.Decision, Scores: map[string]int{}, Issues: raw.Issues}
	for _, k := range reviewScores {
		n, err := strconv.Atoi(strings.TrimSpace(string(raw.Scores[k])))
		if err != nil || n < 1 || n > 5 {
			return Review{}, fmt.Errorf("skor %s harus bilangan bulat 1–5", k)
		}
		rv.Scores[k] = n
	}
	for i, is := range rv.Issues {
		if strings.TrimSpace(is.Role) == "" || strings.TrimSpace(is.Problem) == "" || strings.TrimSpace(is.Fix) == "" {
			return Review{}, fmt.Errorf("issue ke-%d: role, problem, dan fix wajib diisi", i+1)
		}
	}
	if rv.Decision == "revisi" && len(revisionRoles(rv, roles)) == 0 {
		return Review{}, errors.New("revisi tanpa issue untuk peran yang punya tugas di produksi ini")
	}
	return rv, nil
}

// revisionRoles returns the roles of rv's issues that have a task in the
// production (roles), reviewer excluded, in the order they first appear.
func revisionRoles(rv Review, roles map[string]bool) []string {
	var out []string
	seen := map[string]bool{}
	for _, is := range rv.Issues {
		if is.Role == reviewerRole || !roles[is.Role] || seen[is.Role] {
			continue
		}
		seen[is.Role] = true
		out = append(out, is.Role)
	}
	return out
}

// Reasons for a review the engine cannot use, read after "review.json tidak sah: ".
var (
	errReviewMissing   = errors.New("file tidak ada")
	errReviewUnread    = errors.New("file tidak bisa dibaca")
	errReviewIrregular = errors.New("bukan file biasa")
	errReviewStale     = errors.New("review.json belum diperbarui untuk review ini")
	errReviewCopy      = errors.New("salinan review tidak bisa disimpan")
)

// reviewError is Report's error for an unusable review.json: it wraps
// ErrBadInput, so the reporting agent is told to fix the file.
type reviewError struct{ reason string }

func (r *reviewError) Error() string {
	return noteReviewInvalid + r.reason + "; perbaiki lalu laporkan lagi"
}
func (r *reviewError) Unwrap() error { return ErrBadInput }

// readReview reads the production's review.json (see readReviewAt).
func readReview(dir string) ([]byte, time.Time, error) {
	return readReviewAt(dir, reviewFile)
}

// readReviewAt reads the review at rel in the production folder dir: a
// regular file inside dir of at most MaxReviewBytes (one byte more is read,
// so ParseReview rejects larger files), with its modification time. Errors
// are reasons for the owner (see reviewError).
func readReviewAt(dir, rel string) ([]byte, time.Time, error) {
	path, err := store.SafeJoin(dir, rel)
	if err != nil {
		return nil, time.Time{}, err // SafeJoin's reasons are the owner's language
	}
	// Non-blocking: a FIFO swapped in after the output check must not make
	// open wait for a writer with the engine's lock held. It is refused
	// below as not a regular file; reads of a regular file are unaffected.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, time.Time{}, errReviewMissing
	}
	if err != nil {
		return nil, time.Time{}, errReviewUnread
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, errReviewUnread
	}
	if !fi.Mode().IsRegular() {
		return nil, time.Time{}, errReviewIrregular
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxReviewBytes+1))
	if err != nil {
		return nil, time.Time{}, errReviewUnread
	}
	return data, fi.ModTime(), nil
}

// saveReviewCopy writes data to reviews/round-<n>.json in the production
// folder without following symlinks: reviews/ must be a real directory
// (created when missing), and whatever sits at the file's name is removed
// first, then the file is created exclusively. Any failure is errReviewCopy.
func saveReviewCopy(dir string, n int, data []byte) (string, error) {
	name := fmt.Sprintf("round-%d.json", n)
	if err := writeReviewCopy(dir, name, data); err != nil {
		return "", errReviewCopy
	}
	return "reviews/" + name, nil
}

func writeReviewCopy(dir, name string, data []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	fi, err := root.Lstat("reviews")
	if errors.Is(err, fs.ErrNotExist) {
		if err := root.Mkdir("reviews", 0o755); err != nil {
			return err
		}
		fi, err = root.Lstat("reviews")
	}
	if err != nil {
		return err
	}
	if !fi.IsDir() { // a symlink is not a directory here
		return errReviewIrregular
	}
	sub, err := root.OpenRoot("reviews")
	if err != nil {
		return err
	}
	defer sub.Close()
	// The opened directory must be the real reviews/ entry, even if it was
	// swapped for a symlink while it was being opened.
	opened, err := sub.Stat(".")
	if err != nil {
		return err
	}
	after, err := root.Lstat("reviews")
	if err != nil {
		return err
	}
	if !after.IsDir() || !os.SameFile(fi, opened) || !os.SameFile(after, opened) {
		return errReviewIrregular
	}
	if err := sub.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// O_EXCL never follows a symlink, even one created since the removal.
	f, err := sub.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// revisionNote is the retry note of a task whose role the review names.
func revisionNote(k int, round string, rv Review, role string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Revisi dari Reviewer (revisi ke-%d). Review lengkap: %s", k, round)
	for _, is := range rv.Issues {
		if is.Role != role {
			continue
		}
		b.WriteString("\n- ")
		if is.Target != "" {
			b.WriteString(is.Target + ": ")
		}
		b.WriteString(is.Problem + " → " + is.Fix)
	}
	return b.String()
}

// reReviewNote is the review task's retry note after revision k.
func reReviewNote(k int, round string) string {
	return fmt.Sprintf("Review ulang setelah revisi ke-%d. Review sebelumnya: %s. Periksa dulu apakah masalah di sana sudah diperbaiki.",
		k, round)
}

// copyError is the error for a pending review copy that cannot be used any
// more: it wraps ErrBadInput and reads "review tidak bisa dibaca: <reason>".
type copyError struct{ reason string }

func (c *copyError) Error() string { return "review tidak bisa dibaca: " + c.reason }
func (c *copyError) Unwrap() error { return ErrBadInput }

// readRevision reads the review copy at rel (e.g. reviews/round-1.json) in the
// production folder dir and parses it with roles (see ParseReview). The copy
// must still be a valid revisi; any other case is a copyError.
func readRevision(dir, rel string, roles map[string]bool) (Review, error) {
	data, _, err := readReviewAt(dir, filepath.FromSlash(rel))
	var rv Review
	if err == nil {
		rv, err = ParseReview(data, roles)
	}
	if err == nil && rv.Decision != "revisi" {
		err = errors.New(`keputusan di salinan bukan "revisi"`)
	}
	if err != nil {
		return Review{}, &copyError{err.Error()}
	}
	return rv, nil
}
