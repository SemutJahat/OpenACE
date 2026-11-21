// Package assets keeps the files of the asset library in <home>/assets:
// one immutable folder per version, <id>/v<n>/<file...>, and <id>/asset.json
// with the metadata of the latest version.
package assets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// MaxFileSize is the largest file an asset version may hold.
const MaxFileSize = 25 << 20

// MetaFile is the metadata copy at the root of an asset's folder. It is
// reserved: no asset file may carry that name.
const MetaFile = "asset.json"

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Store is the asset folder. Root is <home>/assets.
type Store struct {
	Root string
}

// CheckName reports whether name is a file name an asset may hold: a plain
// base name, not empty, not hidden, without separators, "..", NUL or the
// reserved asset.json.
func CheckName(name string) error {
	switch {
	case name == "" || strings.TrimSpace(name) == "":
		return errors.New("nama file kosong")
	case strings.ContainsAny(name, "/\\\x00"):
		return errors.New("nama file tidak boleh berisi pemisah path: " + name)
	case strings.HasPrefix(name, "."):
		return errors.New("nama file tidak boleh diawali titik: " + name)
	case strings.Contains(name, ".."):
		return errors.New("nama file tidak valid: " + name)
	case strings.EqualFold(name, MetaFile):
		return errors.New("nama file dicadangkan: " + name)
	case len(name) > 200:
		return errors.New("nama file terlalu panjang")
	}
	return nil
}

func checkID(id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("id aset tidak valid")
	}
	return nil
}

// Dir is the folder of one version of asset id.
func (s *Store) Dir(id string, version int) string {
	return filepath.Join(s.Root, id, fmt.Sprintf("v%d", version))
}

// WriteVersion writes files (name to content) as version of asset id and
// returns the names, sorted. The version's folder must not exist yet:
// versions are never changed. On failure nothing is left behind.
func (s *Store) WriteVersion(id string, version int, files map[string]io.Reader) ([]string, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	if version < 1 {
		return nil, errors.New("versi tidak valid")
	}
	names := make([]string, 0, len(files))
	for n := range files {
		if err := CheckName(n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	slices.Sort(names)
	dir := s.Dir(id, version)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return nil, err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, err
	}
	fail := func(err error) ([]string, error) {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	for _, n := range names {
		if err := writeNew(filepath.Join(dir, n), files[n]); err != nil {
			return fail(err)
		}
	}
	if err := s.WriteMeta(id, map[string]any{"id": id, "version": version, "files": names}); err != nil {
		return fail(err)
	}
	return names, nil
}

// WriteMeta replaces <id>/asset.json with v, as JSON.
func (s *Store) WriteMeta(id string, v any) error {
	if err := checkID(id); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Join(s.Root, id), ".asset-*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.Root, id, MetaFile))
}

// writeNew writes r to a new file at path, never following or replacing an
// existing one, and fails past MaxFileSize.
func writeNew(path string, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, MaxFileSize+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > MaxFileSize {
		err = errors.New("file terlalu besar")
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// Files lists the files of a version, sorted.
func (s *Store) Files(id string, version int) ([]string, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(s.Dir(id, version))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.Type().IsRegular() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// CopyInto copies the files of a version into folder dst, creating it. A
// file that already exists there is an error, so nothing is overwritten or
// followed through a link.
func (s *Store) CopyInto(id string, version int, dst string) error {
	names, err := s.Files(id, version)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, n := range names {
		src, err := s.Open(id, version, n)
		if err != nil {
			return err
		}
		err = writeNew(filepath.Join(dst, n), src)
		src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// Open opens a file of a version for reading. Only a regular file with a
// plain name opens.
func (s *Store) Open(id string, version int, file string) (*os.File, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	if err := CheckName(file); err != nil {
		return nil, err
	}
	p := filepath.Join(s.Dir(id, version), file)
	if fi, err := os.Lstat(p); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	return os.Open(p)
}

// RemoveAll deletes every version of asset id.
func (s *Store) RemoveAll(id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(s.Root, id))
}

// RemoveVersion deletes one version's folder (a version whose row was not
// stored).
func (s *Store) RemoveVersion(id string, version int) error {
	if err := checkID(id); err != nil {
		return err
	}
	return os.RemoveAll(s.Dir(id, version))
}

// IsMedia reports whether head, the first bytes of a file, is an image
// (PNG, JPEG, WebP, GIF) or audio (MP3, WAV, OGG, M4A, FLAC), by magic
// bytes alone.
func IsMedia(head []byte) bool {
	h := func(prefix string) bool { return bytes.HasPrefix(head, []byte(prefix)) }
	switch {
	case h("\x89PNG\r\n\x1a\n"), h("\xff\xd8\xff"), h("GIF87a"), h("GIF89a"):
		return true
	case h("ID3"), len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0:
		return true // MP3: ID3 tag or frame sync
	case h("OggS"), h("fLaC"):
		return true
	case len(head) >= 12 && h("RIFF") && (string(head[8:12]) == "WEBP" || string(head[8:12]) == "WAVE"):
		return true
	case len(head) >= 12 && string(head[4:8]) == "ftyp":
		return mediaBrands[string(head[8:12])]
	}
	return false
}

// mediaBrands are the ISO media major brands of audio (M4A, M4B) and
// images (AVIF, HEIC). Video brands (isom, mp42, ...) are not media here.
var mediaBrands = map[string]bool{
	"M4A ": true, "M4B ": true,
	"avif": true, "avis": true, "heic": true, "heix": true, "mif1": true, "msf1": true,
}
