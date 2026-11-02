// Command kdctl is the operator desk CLI. It signs an allow-listed operator
// in with Google and calls kodama-platform with a short-lived bearer.
//
//	go run ./cmd/kdctl --env dev login
//	go run ./cmd/kdctl --env dev settings clone --presence donor-aino
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/aenimalabs/kodama/internal/kdctl"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		code := 1
		msg := err.Error()
		var ee *kdctl.ExitError
		if errors.As(err, &ee) {
			code = ee.Code
			msg = ee.Msg
		}
		if msg != "" {
			fmt.Fprintf(os.Stderr, "%s\n", msg)
		}
		os.Exit(code)
	}
}

func run(args []string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	dir, err := kdctl.ConfigDir()
	if err != nil {
		return err
	}
	return kdctl.Run(ctx, args, kdctl.IO{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}, kdctl.NewStore(dir), nil)
}
