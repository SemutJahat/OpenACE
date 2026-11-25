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
		return "", false, fmt.Errorf("entri arsip memakai path absolut: %q", name)
	}
	parts := strings.Split(name, "/")
	for _, c := range parts {
		if c == ".." {
			return "", false, fmt.Errorf("entri arsip keluar dari folder tujuan: %q", name)
		}
	}
	rel := path.Clean(strings.Join(parts[1:], "/"))
	if len(parts) < 2 || rel == "." || rel == "" {
		return "", false, nil
	}
	return rel, true, nil
}

// checkLink refuses a symlink whose target is absolute or resolves outside
// the root (rel is the link's own root-relative path). os.Root enforces the
// same on disk; this gives the clear message.
func checkLink(rel, linkname string) error {
	if strings.HasPrefix(linkname, "/") || strings.HasPrefix(linkname, "\\") || filepath.IsAbs(linkname) {
		return fmt.Errorf("symlink menunjuk ke path absolut: %q", linkname)
	}
	resolved := path.Join(path.Dir(rel), strings.ReplaceAll(linkname, "\\", "/"))
	if resolved == ".." || strings.HasPrefix(resolved, "../") {
		return fmt.Errorf("symlink keluar dari folder tujuan: %q", linkname)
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
			if err := root.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			total += h.Size
			if total > maxExtracted {
				return errors.New("arsip terlalu besar setelah diekstrak")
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
				return fmt.Errorf("hard link tanpa target: %q", h.Name)
			}
			if err := root.MkdirAll(path.Dir(p), 0o755); err != nil {
				return err
			}
			if err := root.Link(old, p); err != nil {
				return err
			}
		default:
			// Hard links, devices and the like are not in Node's archives.
			return fmt.Errorf("jenis entri arsip tidak didukung: %q", h.Name)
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
				return errors.New("arsip terlalu besar setelah diekstrak")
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
			return fmt.Errorf("jenis entri arsip tidak didukung: %q", f.Name)
		}
	}
	return nil
}

func makeLink(root *os.Root, p, linkname string) error {
	if err := checkLink(p, linkname); err != nil {
		return err
	}
	if err := root.MkdirAll(path.Dir(p), 0o755); err != nil {
		return err
	}
	return root.Symlink(linkname, p)
}

// writeFile creates p under root from r, keeping the executable bits of mode.
func writeFile(root *os.Root, p string, r io.Reader, mode os.FileMode) error {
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
