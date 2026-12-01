// Command onboarding-tool provides the CI/dev-loop entry points for the
// onboarding graph: `validate` (fails with a non-zero exit and every
// problem found if the graph is unsound — wired into CI, see
// tasks/onboarding.py) and `graph` (prints a mermaid diagram for review).
//
// Deliberately a thin binary, not business logic — see
// .cursor/rules/go-architecture.mdc's "thin main" rule. All real logic
// lives in internal/onboarding.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/aenimalabs/kodama/internal/onboarding"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: onboarding-tool <validate|graph> [--root=onboarding]")
	}
	cmd := args[0]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	root := fs.String("root", onboarding.DefaultRoot(), "path to the onboarding definitions directory")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	def, err := onboarding.Load(*root)
	if err != nil {
		return fmt.Errorf("load: %w", err)
	}

	switch cmd {
	case "validate":
		if err := onboarding.Validate(def); err != nil {
			return err
		}
		fmt.Printf("onboarding: OK — %d section(s), %d instrument(s), %d module(s), %d fact(s), %d template void(s)\n",
			len(def.SectionIDs), len(def.Instruments), len(def.Modules), len(def.Facts), len(def.Voids))
		return nil
	case "graph":
		if err := onboarding.Validate(def); err != nil {
			fmt.Fprintln(os.Stderr, "warning: rendering an invalid graph:")
			fmt.Fprintln(os.Stderr, err)
		}
		fmt.Print(onboarding.RenderMermaid(def))
		return nil
	default:
		return fmt.Errorf("unknown command %q (want validate|graph)", cmd)
	}
}
