package agbridge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// accountFile is what one sealed accounts/<id>.json holds.
type accountFile struct {
	Email        string    `json:"email"`
	RefreshToken string    `json:"refresh_token"`
	Project      string    `json:"project"`
	Tier         string    `json:"tier"`
	Created      time.Time `json:"created"`
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// accountID is the first 16 hex characters of sha256 of the lowered, trimmed email.
func accountID(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:])[:16]
}

func (b *Bridge) accountsDir() string { return filepath.Join(b.opts.Home, "accounts") }

// saveAccount seals f and writes it atomically with mode 0600.
func (b *Bridge) saveAccount(f accountFile) (string, error) {
	id := accountID(f.Email)
	data, err := json.Marshal(f)
	if err != nil {
		return "", errors.New("agbridge: encode account")
	}
	if b.opts.Sealer != nil {
		if data, err = b.opts.Sealer.Seal(data); err != nil {
			return "", errors.New("agbridge: seal account")
		}
	}
	b.storeMu.Lock()
	defer b.storeMu.Unlock()
	tmp, err := os.CreateTemp(b.accountsDir(), ".tmp-*")
	if err != nil {
		return "", errors.New("agbridge: write account")
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Chmod(name, 0o600) != nil ||
		os.Rename(name, filepath.Join(b.accountsDir(), id+".json")) != nil {
		os.Remove(name)
		return "", errors.New("agbridge: write account")
	}
	return id, nil
}

// loadAccounts reads every sealed account file. A file that does not open or
// parse (including a plain, unsealed one when a Sealer is set) is skipped.
func (b *Bridge) loadAccounts() (map[string]accountFile, error) {
	b.storeMu.Lock()
	defer b.storeMu.Unlock()
	ents, err := os.ReadDir(b.accountsDir())
	if err != nil {
		return nil, errors.New("agbridge: read accounts")
	}
	out := map[string]accountFile{}
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || !idPattern.MatchString(id) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(b.accountsDir(), e.Name()))
		if err != nil {
			continue
		}
		if b.opts.Sealer != nil {
			if data, err = b.opts.Sealer.Open(data); err != nil {
				continue
			}
		}
		var f accountFile
		if json.Unmarshal(data, &f) != nil || f.Email == "" || accountID(f.Email) != id {
			continue
		}
		out[id] = f
	}
	return out, nil
}

// removeAccountFile deletes an account file; ErrUnknownAccount if absent.
func (b *Bridge) removeAccountFile(id string) error {
	if !idPattern.MatchString(id) {
		return ErrUnknownAccount
	}
	b.storeMu.Lock()
	defer b.storeMu.Unlock()
	err := os.Remove(filepath.Join(b.accountsDir(), id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return ErrUnknownAccount
	}
	if err != nil {
		return errors.New("agbridge: remove account")
	}
	return nil
}
