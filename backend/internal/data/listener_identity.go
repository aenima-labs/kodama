package data

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aenimalabs/kodama/internal/data/catalog"
)

// A session's listener id picks the compiled folder and the raw turns the
// session reads. A device token minted for a named listener carries that id.
// Every other bearer's caller sends one, which CheckClientListenerID vets.

// AnonymousListenerPrefix begins the id the server makes up for a session
// whose caller sends none.
const AnonymousListenerPrefix = "anonymous-"

const maxClientListenerID = 64

var (
	// ErrListenerIDFormat refuses an id a caller may not choose.
	ErrListenerIDFormat = errors.New(`identity must be 1 to 64 of a-z, 0-9, "-" and "_", and must not start with "` + AnonymousListenerPrefix + `"`)
	// ErrListenerIDNamed refuses a named listener's id.
	ErrListenerIDNamed = errors.New("identity belongs to a named listener; sign in with that listener's passkey")
)

// NamedListeners looks up the platform catalog's listeners.
type NamedListeners interface {
	GetListener(ctx context.Context, id string) (catalog.Listener, error)
}

// CheckClientListenerID says whether a caller whose bearer names no listener
// may join a session as id. The id must be spelled as its folder is (see
// ListenerCompiledPrefix), so two ids never share a folder, on a
// case-insensitive filesystem either; it must not be one the server makes up
// for an unnamed session; and it must not be a named listener's, on any
// presence, revoked or not. listeners is nil without a platform catalog. A
// failed lookup is an error, so the caller refuses the session.
func CheckClientListenerID(ctx context.Context, listeners NamedListeners, id string) error {
	if !isClientListenerID(id) {
		return ErrListenerIDFormat
	}
	if listeners == nil {
		return nil
	}
	_, err := listeners.GetListener(ctx, id)
	switch {
	case err == nil:
		return ErrListenerIDNamed
	case errors.Is(err, catalog.ErrNotFound):
		return nil
	default:
		return fmt.Errorf("check listener id: %w", err)
	}
}

func isClientListenerID(id string) bool {
	if id == "" || len(id) > maxClientListenerID || strings.HasPrefix(id, AnonymousListenerPrefix) {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
