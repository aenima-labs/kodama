package kdctl

import "fmt"

// Exit codes for kdctl. 0 is success.
const (
	ExitFailure    = 1
	ExitUsage      = 2
	ExitUnauth     = 3
	ExitNotFound   = 4
	ExitValidation = 5
)

// ExitError is a failure with a process exit code. Msg is printed to stderr.
// It is empty when the flag package already printed the reason.
type ExitError struct {
	Code int
	Msg  string
}

func (e *ExitError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	return fmt.Sprintf("exit %d", e.Code)
}

func fail(code int, format string, args ...any) error {
	return &ExitError{Code: code, Msg: fmt.Sprintf(format, args...)}
}
