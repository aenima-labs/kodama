//go:build darwin

package kdctl

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

const keychainService = "kdctl"

// keychainStore tries the macOS keychain, then the file store.
type keychainStore struct {
	file FileStore
}

// NewStore prefers the macOS keychain and falls back to dir.
func NewStore(dir string) Store {
	return keychainStore{file: FileStore{Dir: dir}}
}

func (k keychainStore) storeDir() string { return k.file.Dir }

func (k keychainStore) Save(env, token string) error {
	if err := keychainSave(env, token); err != nil {
		if ferr := k.file.Save(env, token); ferr != nil {
			return ferr
		}
		return errKeychainFallback
	}
	_ = k.file.Delete(env)
	return nil
}

func (k keychainStore) Load(env string) (string, error) {
	if tok, err := keychainLoad(env); err == nil && tok != "" {
		return tok, nil
	}
	return k.file.Load(env)
}

func (k keychainStore) Delete(env string) error {
	_ = keychainDelete(env)
	return k.file.Delete(env)
}

// keychainSave passes the token on stdin of `security -i`, not as an argument,
// so it does not show up in the process list. The command output is discarded
// because `security` echoes the line it read.
func keychainSave(env, token string) error {
	if strings.ContainsAny(token, " \t\r\n\"'\\") {
		return errors.New("refusing to store a token with whitespace or quotes")
	}
	cmd := exec.Command("security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf(
		"add-generic-password -U -s %s -a %s -w %s -T /usr/bin/security\n",
		keychainService, env, token,
	))
	if err := cmd.Run(); err != nil {
		return errors.New("keychain refused the item")
	}
	return nil
}

func keychainLoad(env string) (string, error) {
	cmd := exec.Command("security", "find-generic-password", "-s", keychainService, "-a", env, "-w")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func keychainDelete(env string) error {
	return exec.Command("security", "delete-generic-password", "-s", keychainService, "-a", env).Run()
}
