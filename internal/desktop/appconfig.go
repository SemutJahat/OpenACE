// Package desktop holds the logic of the OpenACE desktop app that does not
// need the GUI: its own config file, the port it serves on, which pages stay
// in its window, and the server it runs in-process.
package desktop

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// AppConfig is the desktop app's app.json. Home is the OpenACE home ("" is
// the default, $OPENACE_HOME or ~/.openace); Port is the loopback port of
// the last launch (0 is the default, 7878).
type AppConfig struct {
	Home string `json:"home"`
	Port int    `json:"port"`
}

// LoadConfig reads the config at path. A missing file is the zero config.
func LoadConfig(path string) (AppConfig, error) {
	var c AppConfig
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return AppConfig{}, err
	}
	return c, nil
}

// SaveConfig writes c to path atomically, with mode 0600, creating its
// folder when needed.
func SaveConfig(path string, c AppConfig) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".app-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp)
		}
	}()
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Chmod(0o600)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	ok = true
	return nil
}
