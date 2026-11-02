package kdctl

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// errKeychainFallback means the macOS keychain could not take the token and
// the file store has it instead. Login treats this as success and says so.
var errKeychainFallback = errors.New("keychain unavailable")

// Store keeps one bearer per environment. Implementations must not log it.
type Store interface {
	Save(env, token string) error
	Load(env string) (string, error)
	Delete(env string) error
}

// FileStore writes ~/.config/kdctl/credentials.json at mode 0600.
type FileStore struct {
	Dir string
}

type fileCreds struct {
	Tokens map[string]string `json:"tokens"`
}

func (f FileStore) path() string {
	return filepath.Join(f.Dir, "credentials.json")
}

func (f FileStore) Save(env, token string) error {
	if env == "" || token == "" {
		return errors.New("missing credential")
	}
	if err := os.MkdirAll(f.Dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(f.Dir, 0o700); err != nil {
		return err
	}
	creds, err := f.read()
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if creds.Tokens == nil {
		creds.Tokens = map[string]string{}
	}
	creds.Tokens[env] = token
	raw, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := f.path() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, f.path()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (f FileStore) Load(env string) (string, error) {
	creds, err := f.read()
	if err != nil {
		if os.IsNotExist(err) {
			return "", os.ErrNotExist
		}
		return "", err
	}
	tok := creds.Tokens[env]
	if tok == "" {
		return "", os.ErrNotExist
	}
	return tok, nil
}

func (f FileStore) Delete(env string) error {
	creds, err := f.read()
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	delete(creds.Tokens, env)
	if len(creds.Tokens) == 0 {
		err := os.Remove(f.path())
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	raw, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(f.path(), append(raw, '\n'), 0o600)
}

func (f FileStore) read() (fileCreds, error) {
	raw, err := os.ReadFile(f.path())
	if err != nil {
		return fileCreds{}, err
	}
	var creds fileCreds
	if err := json.Unmarshal(raw, &creds); err != nil {
		return fileCreds{}, err
	}
	return creds, nil
}

func (f FileStore) storeDir() string { return f.Dir }

// ConfigDir is ~/.config/kdctl.
func ConfigDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "kdctl"), nil
}
