//go:build !darwin

package kdctl

// NewStore keeps bearers in dir. macOS uses the keychain instead.
func NewStore(dir string) Store {
	return FileStore{Dir: dir}
}
