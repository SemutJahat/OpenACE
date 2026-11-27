// Package skills manages the skill library: folders holding a SKILL.md
// (Claude format), with built-in skills embedded in the binary.
package skills

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	ErrInvalid  = errors.New("invalid skill")
	ErrExists   = errors.New("skill already exists")
	ErrBuiltin  = errors.New("built-in skill")
	ErrNotFound = errors.New("skill not found")
)

const (
	maxImportFiles = 200
	maxImportBytes = 20 << 20
	skillFile      = "SKILL.md"
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// ValidName checks a skill name.
func ValidName(name string) bool { return nameRe.MatchString(name) }

type Skill struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Dir         string `json:"dir"`
	Builtin     bool   `json:"builtin"`
	Edited      bool   `json:"edited"`
}

type Library struct{ root string }

// Open creates root, then copies each built-in skill whose folder does not
// exist yet, and updates a built-in SKILL.md that is still byte-equal to an
// old version (see oldBuiltinSkills); a skill the owner changed is not touched.
func Open(root string) (*Library, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	l := &Library{root: root}
	names, err := builtinNames()
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		// A folder already there is the owner's, unless it has no SKILL.md:
		// then a seed crashed half-way, and it is written again.
		if fi, err := os.Lstat(filepath.Join(root, n)); err == nil {
			if !fi.IsDir() {
				continue
			}
			if _, err := os.Lstat(filepath.Join(root, n, skillFile)); !errors.Is(err, fs.ErrNotExist) {
				if err := l.upgradeBuiltin(n); err != nil {
					return nil, err
				}
				continue
			}
		}
		if err := l.writeBuiltin(n); err != nil {
			return nil, err
		}
	}
	return l, nil
}

func builtinNames() ([]string, error) {
	ents, err := fs.ReadDir(builtinFS, "builtin")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func builtinSkillMD(name string) ([]byte, bool) {
	if !ValidName(name) {
		return nil, false
	}
	b, err := builtinFS.ReadFile(path.Join("builtin", name, skillFile))
	return b, err == nil
}

// writeBuiltin writes every file of the embedded version, overwriting existing ones.
func (l *Library) writeBuiltin(name string) error {
	base := path.Join("builtin", name)
	return fs.WalkDir(builtinFS, base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, base), "/")
		dst := filepath.Join(l.root, name, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := builtinFS.ReadFile(p)
		if err != nil {
			return err
		}
		return writeAtomic(dst, b)
	})
}

func writeAtomic(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// parseFrontmatter reads the `key: value` lines between two `---` lines.
func parseFrontmatter(content string) (map[string]string, error) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, fmt.Errorf("%w: frontmatter not found", ErrInvalid)
	}
	fm := map[string]string{}
	for _, ln := range lines[1:] {
		if strings.TrimSpace(ln) == "---" {
			return fm, nil
		}
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
			v = v[1 : len(v)-1]
		}
		fm[strings.TrimSpace(k)] = v
	}
	return nil, fmt.Errorf("%w: frontmatter is not closed with ---", ErrInvalid)
}

// validate checks the content of a SKILL.md and returns its name and description.
func validate(content string) (name, desc string, err error) {
	fm, err := parseFrontmatter(content)
	if err != nil {
		return "", "", err
	}
	name, desc = fm["name"], fm["description"]
	if !ValidName(name) {
		return "", "", fmt.Errorf("%w: bad name %q", ErrInvalid, name)
	}
	if desc == "" {
		return "", "", fmt.Errorf("%w: empty description", ErrInvalid)
	}
	return name, desc, nil
}

func (l *Library) load(name string) (Skill, string, error) {
	if !ValidName(name) {
		return Skill{}, "", fmt.Errorf("%w: bad name %q", ErrInvalid, name)
	}
	dir := filepath.Join(l.root, name)
	b, err := os.ReadFile(filepath.Join(dir, skillFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Skill{}, "", fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	if err != nil {
		return Skill{}, "", err
	}
	_, desc, err := validate(string(b))
	if err != nil {
		return Skill{}, "", err
	}
	s := Skill{Name: name, Description: desc, Dir: dir}
	if emb, ok := builtinSkillMD(name); ok {
		s.Builtin = true
		s.Edited = !bytes.Equal(emb, b)
	}
	return s, string(b), nil
}

// List returns the skills sorted by name; broken skills are skipped.
func (l *Library) List() ([]Skill, error) {
	ents, err := os.ReadDir(l.root)
	if err != nil {
		return nil, err
	}
	var out []Skill
	for _, e := range ents {
		if !e.IsDir() || !ValidName(e.Name()) {
			continue
		}
		s, _, err := l.load(e.Name())
		if err != nil {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (l *Library) Get(name string) (Skill, string, error) { return l.load(name) }

// Put writes SKILL.md after validation. The folder is created if missing.
func (l *Library) Put(name, content string) error {
	if !ValidName(name) {
		return fmt.Errorf("%w: bad name %q", ErrInvalid, name)
	}
	fmName, _, err := validate(content)
	if err != nil {
		return err
	}
	if fmName != name {
		return fmt.Errorf("%w: name in the frontmatter (%s) must match the folder name (%s)", ErrInvalid, fmName, name)
	}
	return writeAtomic(filepath.Join(l.root, name, skillFile), []byte(content))
}

// Import copies a Claude-format skill folder into the library.
func (l *Library) Import(srcDir string) (Skill, error) {
	md, err := os.ReadFile(filepath.Join(srcDir, skillFile))
	if err != nil {
		return Skill{}, fmt.Errorf("%w: SKILL.md not found in the folder", ErrInvalid)
	}
	name, _, err := validate(string(md))
	if err != nil {
		return Skill{}, err
	}
	dst := filepath.Join(l.root, name)
	if _, err := os.Lstat(dst); err == nil {
		return Skill{}, fmt.Errorf("%w: %s", ErrExists, name)
	}
	tmp, err := os.MkdirTemp(l.root, ".import-*")
	if err != nil {
		return Skill{}, err
	}
	defer os.RemoveAll(tmp)
	files, total := 0, int64(0)
	err = filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(srcDir, p)
		if rel == "." {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlinks are not allowed (%s)", ErrInvalid, rel)
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(tmp, rel), 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%w: not a regular file (%s)", ErrInvalid, rel)
		}
		files++
		if files > maxImportFiles {
			return fmt.Errorf("%w: more than %d files", ErrInvalid, maxImportFiles)
		}
		return copyFile(p, filepath.Join(tmp, rel), &total)
	})
	if err != nil {
		return Skill{}, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return Skill{}, err
	}
	os.Chmod(dst, 0o755)
	s, _, err := l.load(name)
	return s, err
}

func copyFile(src, dst string, total *int64) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	remaining := maxImportBytes - *total
	n, err := io.Copy(out, io.LimitReader(in, remaining+1))
	*total += n
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if *total > maxImportBytes {
		return fmt.Errorf("%w: larger than 20 MiB", ErrInvalid)
	}
	return nil
}

// Delete removes a skill made by the owner. A built-in skill can only be reset.
func (l *Library) Delete(name string) error {
	if !ValidName(name) {
		return fmt.Errorf("%w: bad name %q", ErrInvalid, name)
	}
	if _, ok := builtinSkillMD(name); ok {
		return fmt.Errorf("%w: %s cannot be deleted, only reset to the built-in version", ErrBuiltin, name)
	}
	dir := filepath.Join(l.root, name)
	if _, err := os.Lstat(dir); err != nil {
		return fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	return os.RemoveAll(dir)
}

// Reset overwrites a built-in skill with the embedded version.
func (l *Library) Reset(name string) error {
	if _, ok := builtinSkillMD(name); !ok {
		return fmt.Errorf("%w: %s has no built-in version", ErrNotFound, name)
	}
	return l.writeBuiltin(name)
}

// Path returns the skill folder.
func (l *Library) Path(name string) (string, error) {
	s, _, err := l.load(name)
	if err != nil {
		return "", err
	}
	return s.Dir, nil
}
