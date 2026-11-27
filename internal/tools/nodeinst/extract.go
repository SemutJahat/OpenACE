package nodeinst

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// maxExtracted bounds the bytes written by one extraction (1 GiB), so a
// crafted archive cannot fill the disk.
const maxExtracted int64 = 1 << 30

// target maps an archive entry name to a slash path relative to the extraction
// root. The archive's
// single top folder (node-vX-os-arch/) is dropped. Absolute names and any
// ".." component are refused. ok is false for the top folder itself.
func target(name string) (p string, ok bool, err error) {
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(name, "/") || (len(name) > 1 && name[1] == ':') {
		return "", false, fmt.Errorf("archive entry uses an absolute path: %q", name)
	}
	parts := strings.Split(name, "/")
	for _, c := range parts {
		if c == ".." {
			return "", false, fmt.Errorf("archive entry escapes the target folder: %q", name)
		}
	}
	rel := path.Clean(strings.Join(parts[1:], "/"))
	if len(parts) < 2 || rel == "." || rel == "" {
		return "", false, nil
	}
	return rel, true, nil
}

// checkLink refuses a symlink whose target is absolute or resolves outside
// the root (rel is the link's own root-relative path), as text. It does not
// see parents that are earlier symlinks; noSymlinkParents covers those, and
// os.Root only stops writes through a link, not a link whose target points out.
func checkLink(rel, linkname string) error {
	if strings.HasPrefix(linkname, "/") || strings.HasPrefix(linkname, "\\") || filepath.IsAbs(linkname) {
		return fmt.Errorf("symlink points to an absolute path: %q", linkname)
	}
	resolved := path.Join(path.Dir(rel), strings.ReplaceAll(linkname, "\\", "/"))
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return fmt.Errorf("symlink escapes the target folder: %q", linkname)
	}
	return nil
}

// noSymlinkParents refuses an entry whose parent folder (or, with self, the
// path itself) is an existing symlink. Node archives never put entries under
// a symlinked folder, and following one could create links that escape.
func noSymlinkParents(root *os.Root, rel string, self bool) error {
	parts := strings.Split(rel, "/")
	if !self {
		parts = parts[:len(parts)-1]
	}
	for i := range parts {
		prefix := strings.Join(parts[:i+1], "/")
		fi, err := root.Lstat(prefix)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive entry is under a symlink: %q", rel)
		}
	}
	return nil
}

// extractTarGz unpacks a Node tar.gz into dest.
func extractTarGz(r io.Reader, dest string) error {
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		p, ok, err := target(h.Name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := noSymlinkParents(root, p, true); err != nil {
				return err
			}
			if err := root.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			total += h.Size
			if total > maxExtracted {
				return errors.New("the archive is too large once extracted")
			}
			if err := writeFile(root, p, tr, h.FileInfo().Mode()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := makeLink(root, p, h.Linkname); err != nil {
				return err
			}
		case tar.TypeLink:
			// A hard link must name an earlier entry of the same archive.
			old, ok, err := target(h.Linkname)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("hard link without a target: %q", h.Name)
			}
			if err := noSymlinkParents(root, p, false); err != nil {
				return err
			}
			if err := root.MkdirAll(path.Dir(p), 0o755); err != nil {
				return err
			}
			if err := root.Link(old, p); err != nil {
				return err
			}
		default:
			// Devices, FIFOs and the like are not in Node's archives.
			return fmt.Errorf("unsupported archive entry type: %q", h.Name)
		}
	}
}

// extractZip unpacks a Node zip into dest.
func extractZip(r io.ReaderAt, size int64, dest string) error {
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return err
	}
	var total int64
	for _, f := range zr.File {
		p, ok, err := target(f.Name)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		mode := f.Mode()
		switch {
		case mode.IsDir():
			if err := noSymlinkParents(root, p, true); err != nil {
				return err
			}
			if err := root.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case mode&os.ModeSymlink != 0:
			rc, err := f.Open()
			if err != nil {
				return err
			}
			b, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return err
			}
			if err := makeLink(root, p, string(b)); err != nil {
				return err
			}
		case mode.IsRegular():
			total += int64(f.UncompressedSize64)
			if total > maxExtracted {
				return errors.New("the archive is too large once extracted")
			}
			rc, err := f.Open()
			if err != nil {
				return err
			}
			err = writeFile(root, p, rc, mode)
			rc.Close()
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported archive entry type: %q", f.Name)
		}
	}
	return nil
}

func makeLink(root *os.Root, p, linkname string) error {
	if err := checkLink(p, linkname); err != nil {
		return err
	}
	if err := noSymlinkParents(root, p, false); err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(p), 0o755); err != nil {
		return err
	}
	return root.Symlink(linkname, p)
}

// writeFile creates p under root from r, keeping the executable bits of mode.
func writeFile(root *os.Root, p string, r io.Reader, mode os.FileMode) error {
	if err := noSymlinkParents(root, p, false); err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(p), 0o755); err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	if mode&0o111 != 0 {
		perm = 0o755
	}
	f, err := root.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
