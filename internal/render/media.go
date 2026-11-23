package render

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const maxMediaBytes = 200 << 20

// brief/ holds the title-video persona logo and style frames; its .md and
// .txt files are not media and are skipped.
var mediaDirs = []string{"design", "audio", "assets", "slides", "brief"}

var mediaExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".svg": true,
	".mp3": true, ".wav": true, ".m4a": true, ".aac": true, ".ogg": true,
	".mp4": true, ".webm": true, ".mov": true, ".json": true,
	".ttf": true, ".otf": true, ".woff": true, ".woff2": true,
}

func isSymlink(p string) (bool, error) {
	st, err := os.Lstat(p)
	if err != nil {
		return false, err
	}
	return st.Mode()&os.ModeSymlink != 0, nil
}

// copyFile copies src to dst. An existing dst of any non-directory type is
// removed first and the new file created with O_EXCL, so a symlink or hard link
// at dst is never written through.
func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// remotionDirOf returns <prod>/remotion, refusing a symlinked remotion folder.
func remotionDirOf(prodDir string) (string, error) {
	realProd, err := filepath.EvalSymlinks(prodDir)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(realProd, "remotion")
	if l, err := isSymlink(dir); err == nil && l {
		return "", errors.New("folder remotion tidak boleh berupa symlink")
	}
	return dir, nil
}

// PrepareProduction seeds <prod>/remotion from the shared template when
// remotion/src does not exist yet (never overwriting edits) and makes sure
// remotion/public and the node_modules symlink exist.
func (m *Manager) PrepareProduction(prodDir string) error {
	rdir, err := remotionDirOf(prodDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(rdir, 0o755); err != nil {
		return err
	}
	tdir := m.templateDir()
	if _, err := os.Lstat(filepath.Join(rdir, "src")); os.IsNotExist(err) {
		for _, f := range []string{"package.json", "tsconfig.json", "remotion.config.ts"} {
			if err := copyTemplateFile(filepath.Join(tdir, f), filepath.Join(rdir, f)); err != nil {
				return err
			}
		}
		if err := copyTemplateTree(filepath.Join(tdir, "src"), filepath.Join(rdir, "src")); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	pub := filepath.Join(rdir, "public")
	if l, err := isSymlink(pub); err == nil && l {
		return errors.New("folder remotion/public tidak boleh berupa symlink")
	}
	if err := os.MkdirAll(pub, 0o755); err != nil {
		return err
	}
	return ensureNodeModulesLink(filepath.Join(rdir, "node_modules"), filepath.Join(tdir, "node_modules"))
}

func ensureNodeModulesLink(link, target string) error {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	st, err := os.Lstat(link)
	switch {
	case err == nil && st.Mode()&os.ModeSymlink != 0:
		if cur, err := os.Readlink(link); err == nil && cur == absTarget {
			return nil
		}
		if err := os.Remove(link); err != nil {
			return err
		}
	case err == nil:
		return nil // a real folder: leave the owner's setup alone
	case !os.IsNotExist(err):
		return err
	}
	return os.Symlink(absTarget, link)
}

func copyTemplateFile(src, dst string) error {
	st, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return nil
	}
	return copyFile(src, dst, 0o644)
}

func copyTemplateTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type().IsRegular():
			return copyFile(p, target, 0o644)
		}
		return nil // skip symlinks and specials
	})
}

// SyncPublic copies media from <prod>/{design,audio,assets,slides,brief} into
// <prod>/remotion/public/<same path>. Symlinks (files and source folders), other
// extensions and files over 200 MiB are skipped; unchanged files (same size and
// mtime) are not recopied. All writes go through an os.Root on remotion/public,
// so a symlink planted inside public (e.g. public/design -> /outside) makes
// SyncPublic return an error instead of writing outside the production.
func SyncPublic(prodDir string) error {
	rdir, err := remotionDirOf(prodDir)
	if err != nil {
		return err
	}
	realProd := filepath.Dir(rdir)
	// One Root on the production: every read and write below is resolved by the
	// Root, which refuses any path that escapes it through a symlink.
	root, err := os.OpenRoot(realProd)
	if err != nil {
		return err
	}
	defer root.Close()
	pubRel := filepath.Join("remotion", "public")
	if fi, err := root.Lstat(pubRel); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return errors.New("folder remotion/public tidak boleh berupa symlink")
	}
	if err := root.MkdirAll(pubRel, 0o755); err != nil {
		return err
	}
	srcRoot, dstRoot := root, root

	for _, d := range mediaDirs {
		root := filepath.Join(realProd, d)
		if l, err := isSymlink(root); err != nil || l {
			continue // missing, or a symlinked folder: never followed
		}
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.Type()&fs.ModeSymlink != 0 {
				return nil // WalkDir does not follow; skip the link itself
			}
			if e.IsDir() || !e.Type().IsRegular() || !mediaExts[strings.ToLower(filepath.Ext(p))] {
				return nil
			}
			st, err := e.Info()
			if err != nil {
				return err
			}
			if st.Size() > maxMediaBytes {
				return nil
			}
			rel, err := filepath.Rel(realProd, p)
			if err != nil {
				return err
			}
			return syncOne(srcRoot, dstRoot, rel, filepath.Join(pubRel, rel), st)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func syncOne(srcRoot, dstRoot *os.Root, rel, dstRel string, st fs.FileInfo) error {
	if dl, err := dstRoot.Lstat(dstRel); err == nil {
		if dl.Mode().IsRegular() && dl.Size() == st.Size() && dl.ModTime().Equal(st.ModTime()) {
			return nil
		}
		// Replace whatever is there (symlink, hard link, file): never write in place.
		if err := dstRoot.Remove(dstRel); err != nil {
			return err
		}
	}
	if err := dstRoot.MkdirAll(filepath.Dir(dstRel), 0o755); err != nil {
		return err
	}
	in, err := srcRoot.Open(rel)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := dstRoot.OpenFile(dstRel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return dstRoot.Chtimes(dstRel, st.ModTime(), st.ModTime())
}
