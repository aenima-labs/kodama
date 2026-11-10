// Package buildinfo reports the binary's version. The Dockerfiles and CI
// set Version, Commit and Time with -ldflags -X.
package buildinfo

import "fmt"

// Version, Commit and Time are set at link time.
var (
	Version = "dev"
	Commit  = "unknown"
	Time    = ""
)

// String is the version the platform and session rows store.
func String() string {
	if Time == "" {
		return fmt.Sprintf("%s (%s)", Version, Commit)
	}
	return fmt.Sprintf("%s (%s, %s)", Version, Commit, Time)
}
