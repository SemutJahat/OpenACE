package pipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"openace/internal/store"
)

// MaxReviewBytes is the largest review.json the engine reads.
const MaxReviewBytes = 256 << 10

// MaxReviewRounds is how many revisions a review task may start itself.
const MaxReviewRounds = 3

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

// readReview reads the production's review.json: a regular file inside dir
// of at most MaxReviewBytes (one byte more is read, so ParseReview rejects
// larger files).
func readReview(dir string) ([]byte, error) {
	path, err := store.SafeJoin(dir, reviewFile)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("file tidak ada")
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("bukan file biasa")
	}
	return io.ReadAll(io.LimitReader(f, MaxReviewBytes+1))
}

// saveReviewCopy writes data to reviews/round-<n>.json in the production folder.
func saveReviewCopy(dir string, n int, data []byte) (string, error) {
	rel := fmt.Sprintf("reviews/round-%d.json", n)
	sub, err := store.SafeJoin(dir, "reviews")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(sub, 0o755); err != nil {
		return "", err
	}
	path, err := store.SafeJoin(dir, filepath.FromSlash(rel))
	if err != nil {
		return "", err
	}
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s bukan file biasa", rel)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return rel, nil
}

// revisionNote is the retry note of a task whose role the review names.
func revisionNote(k int, round string, rv Review, role string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Revisi dari Reviewer (revisi ke-%d dari %d). Review lengkap: %s", k, MaxReviewRounds, round)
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
	return fmt.Sprintf("Review ulang setelah revisi ke-%d (maksimal %d). Review sebelumnya: %s. Periksa dulu apakah masalah di sana sudah diperbaiki.",
		k, MaxReviewRounds, round)
}
