package kdctl

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// IO is where the CLI reads and writes. Tokens never go to Out or Err.
type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

type app struct {
	ctx       context.Context
	io        IO
	json      bool
	env       string
	client    *Client
	store     Store
	configDir string
	open      func(string) error
}

// Run executes one kdctl invocation.
func Run(ctx context.Context, args []string, streams IO, store Store, open func(string) error) error {
	if streams.Out == nil || streams.Err == nil {
		return fail(ExitFailure, "missing stdout or stderr")
	}
	fs := flag.NewFlagSet("kdctl", flag.ContinueOnError)
	fs.SetOutput(streams.Err)
	env := fs.String("env", "dev", "dev or prod")
	asJSON := fs.Bool("json", false, "print JSON")
	platform := fs.String("platform", "", "platform origin override")
	api := fs.String("api", "", "kodama-api origin override")
	fs.Usage = func() {
		fmt.Fprint(streams.Err, usage)
	}
	if err := fs.Parse(hoistGlobals(args)); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	plat, apiOrigin, err := origins(*env, *platform, *api)
	if err != nil {
		return err
	}
	if open == nil {
		open = openBrowser
	}
	a := &app{
		ctx:  ctx,
		io:   streams,
		json: *asJSON,
		env:  *env,
		client: &Client{
			Platform: plat,
			API:      apiOrigin,
			HTTP:     &http.Client{Timeout: 60 * time.Second},
		},
		store: store,
		open:  open,
	}
	if s, ok := store.(interface{ storeDir() string }); ok {
		a.configDir = s.storeDir()
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fmt.Fprint(streams.Err, usage)
		return &ExitError{Code: ExitUsage}
	}
	switch rest[0] {
	case "login":
		return a.login(rest[1:])
	case "logout":
		return a.logout(rest[1:])
	case "whoami":
		return a.whoami(rest[1:])
	case "presences":
		return a.presences(rest[1:])
	case "settings":
		return a.settings(rest[1:])
	case "prompts":
		return a.prompts(rest[1:])
	case "listeners":
		return a.listeners(rest[1:])
	case "invites":
		return a.invites(rest[1:])
	case "passkeys":
		return a.passkeys(rest[1:])
	case "evals":
		return a.evals(rest[1:])
	case "sessions":
		return a.sessions(rest[1:])
	case "traces":
		return a.traces(rest[1:])
	case "models":
		return a.models(rest[1:])
	case "fixtures":
		return a.fixtures(rest[1:])
	case "memorome":
		return a.memorome(rest[1:])
	default:
		return fail(ExitUsage, "unknown command %q", rest[0])
	}
}

// globalValueFlags take a value; --json does not.
var globalValueFlags = map[string]bool{"env": true, "platform": true, "api": true}

// hoistGlobals moves the global flags in front of the command, so
// `kdctl login --env dev` means `kdctl --env dev login`, as the docs write it.
func hoistGlobals(args []string) []string {
	var globals, rest []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !strings.HasPrefix(arg, "-") || arg == "-" || arg == "--" {
			rest = append(rest, arg)
			continue
		}
		switch {
		case name == "json":
			globals = append(globals, arg)
		case globalValueFlags[name] && hasValue:
			globals = append(globals, arg)
		case globalValueFlags[name] && i+1 < len(args):
			globals = append(globals, arg, args[i+1])
			i++
		default:
			rest = append(rest, arg)
		}
	}
	return append(globals, rest...)
}

const usage = `kdctl [--env dev|prod] [--json] [--platform URL] [--api URL] <command>

  login
  logout
  whoami
  presences list|get|set|rename
  settings list|show|clone|set|diff|deploy
  prompts list [name]
  prompts show <name> [--version N]
  prompts diff <name> [--from N] [--to N]   (default: the latest against the one before)
  prompts add <name> --file PATH            (- reads stdin; pins nothing)
  listeners add|list|revoke
  invites mint [--email <address> [--note <text>]]
  passkeys list|revoke|admin
  evals run|compare
  sessions list [--presence SLUG] [--limit N]
  sessions delete --presence SLUG [--listener ID] [--from DATE] [--until DATE] [--yes]   (a dry run without --yes)
  traces show|open
  models
  fixtures apply <name> --presence SLUG
  memorome status|reembed --presence SLUG   (kodama-api eval token in KODAMA_EVAL_TOKEN)
  memorome export --presence SLUG [--out FILE] [--no-embeddings]
  memorome import --presence SLUG --in FILE [--no-embeddings]

`

func origins(env, platform, api string) (string, string, error) {
	switch env {
	case "dev":
		if platform == "" {
			platform = "https://dev.platform.kodama.house"
		}
		if api == "" {
			api = "https://dev.api.kodama.house"
		}
	case "prod":
		if platform == "" {
			platform = "https://platform.kodama.house"
		}
		if api == "" {
			api = "https://api.kodama.house"
		}
	default:
		return "", "", fail(ExitUsage, "--env must be dev or prod")
	}
	return strings.TrimRight(platform, "/"), strings.TrimRight(api, "/"), nil
}

func (a *app) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.io.Err)
	return fs
}

func (a *app) signedIn() error {
	if a.client.Token != "" {
		return nil
	}
	if a.store == nil {
		return fail(ExitUnauth, "not signed in; run kdctl login --env %s", a.env)
	}
	tok, err := a.store.Load(a.env)
	if err != nil || tok == "" {
		return fail(ExitUnauth, "not signed in; run kdctl login --env %s", a.env)
	}
	a.client.Token = tok
	return nil
}

func (a *app) emit(v any, text string) error {
	if a.json {
		enc := json.NewEncoder(a.io.Out)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	fmt.Fprint(a.io.Out, text)
	return nil
}

type presence struct {
	ID               string `json:"id"`
	Slug             string `json:"slug"`
	DisplayName      string `json:"display_name"`
	Status           string `json:"status"`
	Kind             string `json:"kind"`
	ActiveSettingsID string `json:"active_settings_id"`
}

func (a *app) presenceBySlug(slug string) (presence, error) {
	var list []presence
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, "/v1/admin/presences?kind=all", nil, &list); err != nil {
		return presence{}, err
	}
	for _, p := range list {
		if p.Slug == slug {
			return p, nil
		}
	}
	return presence{}, fail(ExitNotFound, "presence %q not found", slug)
}
