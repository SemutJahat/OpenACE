package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// oldBuiltinSkills are the SHA-256 sums of earlier versions of built-in
// SKILL.md files, by skill name. An on-disk SKILL.md byte-equal to one of
// them was never edited by the owner, and Open replaces it with the
// current embedded version; anything else is the owner's and is kept.
// When a built-in SKILL.md changes, add the sum of the version it replaces.
var oldBuiltinSkills = map[string][]string{
	// content-blueprint before Plan 5 (be1ae26): no fetch/transcribe steps,
	// and it forbade copying a reference's script.
	"content-blueprint": {"b0fc5a0ecb2d1e31189f85be14dba687676d73d36ce1701a75e672c382ef297f"},
}

// upgradeBuiltin replaces root/name/SKILL.md with the embedded version
// when it is a regular file equal to a known old version. A symlink or
// any other content is left alone.
func (l *Library) upgradeBuiltin(name string) error {
	sums := oldBuiltinSkills[name]
	if len(sums) == 0 {
		return nil
	}
	md := filepath.Join(l.root, name, skillFile)
	fi, err := os.Lstat(md)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return nil
	}
	b, err := os.ReadFile(md)
	if err != nil {
		return err
	}
	if !slices.Contains(sums, sha256Hex(b)) {
		return nil
	}
	emb, ok := builtinSkillMD(name)
	if !ok {
		return nil
	}
	return writeAtomic(md, emb)
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
