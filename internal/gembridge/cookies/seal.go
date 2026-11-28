package cookies

import (
	"bytes"
	"fmt"
	"sync"
)

// Sealer encrypts and decrypts file contents at rest. *secrets.Box satisfies it.
type Sealer interface {
	Seal([]byte) ([]byte, error)
	Open([]byte) ([]byte, error)
}

// sealMagic starts every sealed file.
const sealMagic = "OASEAL1\n"

var (
	sealerMu sync.RWMutex
	sealer   Sealer
)

// SetSealer sets the package-level sealer. Call it once before any file is read.
// nil means plain files (upstream behaviour).
func SetSealer(s Sealer) {
	sealerMu.Lock()
	sealer = s
	sealerMu.Unlock()
}

func currentSealer() Sealer {
	sealerMu.RLock()
	defer sealerMu.RUnlock()
	return sealer
}

// SealBytes returns data ready to write to disk: sealed with the magic prefix when
// a sealer is set, unchanged otherwise.
func SealBytes(data []byte) ([]byte, error) {
	s := currentSealer()
	if s == nil {
		return data, nil
	}
	sealed, err := s.Seal(data)
	if err != nil {
		return nil, fmt.Errorf("seal: %w", err)
	}
	return append([]byte(sealMagic), sealed...), nil
}

// OpenBytes reverses SealBytes. With a sealer set, a file without the magic prefix
// is refused. name is used only in error messages.
func OpenBytes(raw []byte, name string) ([]byte, error) {
	s := currentSealer()
	if s == nil {
		return raw, nil
	}
	rest, ok := bytes.CutPrefix(raw, []byte(sealMagic))
	if !ok {
		return nil, fmt.Errorf("%s is not sealed; refusing to load a plain file", name)
	}
	plain, err := s.Open(rest)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	return plain, nil
}
