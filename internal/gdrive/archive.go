package gdrive

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// LocalFile is one file of a production folder that belongs in the archive.
// Rel is slash-separated, for example export/instagram/video.mp4. Media marks
// a file that may be deleted locally once it is safely on Drive.
type LocalFile struct {
	Rel   string
	Size  int64
	MD5   string
	Media bool
}

var (
	safeNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	slidePNGRE = regexp.MustCompile(`^slide-[0-9]{2,}\.png$`)
	renderExts = map[string]bool{".mp4": true, ".mov": true, ".webm": true, ".png": true, ".jpg": true, ".jpeg": true}
	errNotFile = errors.New("not a regular file")
)

// IsMedia reports whether name, a file directly in folder ("renders" or a
// platform of export/), is media: a file Collect lists with Media set, which
// an archive run deletes once it is safely on Drive.
func IsMedia(folder, name string) bool {
	if folder == "renders" {
		return renderExts[strings.ToLower(path.Ext(name))]
	}
	return safeNameRE.MatchString(name) && (name == "video.mp4" || slidePNGRE.MatchString(name))
}

// FileMD5 streams the regular file rel of root and returns its size and MD5.
// A symlink, folder or any other non-regular file is an error.
func FileMD5(root *os.Root, rel string) (int64, string, error) {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		ok, err := realDirs(root, rel[:i])
		if err != nil {
			return 0, "", err
		}
		if !ok {
			return 0, "", errNotFile
		}
	}
	fi, err := root.Lstat(rel)
	if err != nil {
		return 0, "", err
	}
	if !fi.Mode().IsRegular() {
		return 0, "", errNotFile
	}
	f, err := root.Open(rel)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, "", err
	}
	if !st.Mode().IsRegular() || !os.SameFile(fi, st) {
		return 0, "", errNotFile
	}
	h := md5.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}

// realDirs reports whether every component of the folder path rel is a real
// folder (not a symlink). A missing folder gives false and no error.
func realDirs(root *os.Root, rel string) (bool, error) {
	parts := strings.Split(rel, "/")
	for i := range parts {
		fi, err := root.Lstat(path.Join(parts[:i+1]...))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return false, nil
			}
			return false, err
		}
		if !fi.IsDir() {
			return false, nil
		}
	}
	return true, nil
}

// listRegular returns the names of the regular files directly in the folder
// rel of root. Every component of rel must be a real folder (no symlink);
// a missing folder gives no names.
func listRegular(root *os.Root, rel string) ([]string, error) {
	ok, err := realDirs(root, rel)
	if err != nil || !ok {
		return nil, err
	}
	sub, err := root.OpenRoot(rel)
	if err != nil {
		return nil, err
	}
	defer sub.Close()
	d, err := sub.Open(".")
	if err != nil {
		return nil, err
	}
	entries, err := d.ReadDir(-1)
	d.Close()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// Collect lists the files of the production folder dir that belong in the
// archive: the regular files with a safe name in export/<platform>/ and the
// media files in renders/. Symlinks, subfolders and missing folders are
// skipped. The result is sorted by Rel.
func Collect(dir string, platforms []string) ([]LocalFile, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var out []LocalFile
	add := func(rel string, media bool) error {
		size, sum, err := FileMD5(root, rel)
		if err != nil {
			if errors.Is(err, errNotFile) || errors.Is(err, os.ErrNotExist) {
				return nil // changed or replaced since the listing: skip
			}
			return err
		}
		out = append(out, LocalFile{Rel: rel, Size: size, MD5: sum, Media: media})
		return nil
	}
	for _, p := range platforms {
		names, err := listRegular(root, "export/"+p)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			if !safeNameRE.MatchString(n) {
				continue
			}
			if err := add("export/"+p+"/"+n, IsMedia(p, n)); err != nil {
				return nil, err
			}
		}
	}
	names, err := listRegular(root, "renders")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		if !IsMedia("renders", n) {
			continue
		}
		if err := add("renders/"+n, true); err != nil {
			return nil, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out, nil
}

// Placement is one file to upload to Drive. Dir is "" for the top of the
// production's Drive folder, otherwise the platform name or "renders". Rels
// lists every local file with this content.
type Placement struct {
	Dir, Name string
	Size      int64
	MD5       string
	Rels      []string
}

// Layout decides where each distinct content goes on Drive. Files with the
// same MD5 are uploaded once: at the top when shared by several files, else
// in their own folder. The result is sorted by (Dir, Name).
func Layout(files []LocalFile) []Placement {
	var order []string
	groups := map[string][]LocalFile{}
	for _, f := range files {
		key := f.MD5
		if f.Size == 0 {
			key = "empty:" + f.Rel // empty files never merge: all share one MD5
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], f)
	}
	taken := map[string]bool{}
	var out []Placement
	for _, key := range order {
		g := groups[key]
		pl := Placement{Size: g[0].Size, MD5: g[0].MD5}
		for _, f := range g {
			pl.Rels = append(pl.Rels, f.Rel)
		}
		base := path.Base(g[0].Rel)
		if len(g) == 1 {
			pl.Dir = path.Base(path.Dir(g[0].Rel))
			pl.Name = base
		} else {
			name := base
			ext := path.Ext(base)
			stem := strings.TrimSuffix(base, ext)
			for i := 2; taken[name]; i++ {
				name = stem + "-" + strconv.Itoa(i) + ext
			}
			taken[name] = true
			pl.Name = name
		}
		out = append(out, pl)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir < out[j].Dir
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// FolderName is the Drive folder name of a production: the creation date and
// the title (trimmed, at most 100 runes, "/" replaced), or the id when the
// title is empty.
func FolderName(created time.Time, title, id string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		t = id
	}
	if utf8.RuneCountInString(t) > 100 {
		t = string([]rune(t)[:100])
	}
	t = strings.ReplaceAll(t, "/", "-")
	return created.Format("2006-01-02") + " " + t
}
