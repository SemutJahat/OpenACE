// Package secrets encrypts tool credentials with AES-256-GCM, under a key
// kept in <home>/secret.key.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const keyFile = "secret.key"

// Box seals and opens values.
type Box struct{ aead cipher.AEAD }

// Open reads <home>/secret.key, creating it (32 random bytes, mode 0600, in
// a 0700 folder) when it does not exist. A key file readable by others is
// refused. Windows has no Unix mode bits (Go reports every file as 0666);
// there the file lives in the user's own profile and its ACL guards it.
func Open(home string) (*Box, error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(home, keyFile)
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, err
		}
		_, werr := f.Write(key)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return nil, werr
		}
	} else if err != nil {
		return nil, err
	} else {
		fi, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("%s terlalu longgar (mode %04o): jalankan chmod 600 atau hapus file itu", path, fi.Mode().Perm())
		}
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("%s rusak: panjang kunci %d, seharusnya 32 byte", path, len(key))
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	return &Box{aead: g}, nil
}

// Seal returns nonce(12) || ciphertext.
func (b *Box) Seal(plain []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, plain, nil), nil
}

// Open reverses Seal; it fails on any change to sealed.
func (b *Box) Open(sealed []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n+b.aead.Overhead() {
		return nil, errors.New("secrets: data terlalu pendek")
	}
	p, err := b.aead.Open(nil, sealed[:n], sealed[n:], nil)
	if err != nil {
		return nil, errors.New("secrets: gagal membuka (kunci salah atau data berubah)")
	}
	return p, nil
}
