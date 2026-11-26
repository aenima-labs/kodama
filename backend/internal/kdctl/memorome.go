package kdctl

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// The memorome commands maintain one presence's memorome store. They call
// kodama-api's eval routes directly, not the platform, with the eval token:
// KODAMA_EVAL_TOKEN, or the laptop stack's default when --api is this machine.
const localEvalToken = "dev-eval-token"

// evalClient is a client for kodama-api's /v1/eval routes. timeout bounds one
// request; an import or a re-embed step runs longer than a catalog call.
func (a *app) evalClient(timeout time.Duration) (*Client, error) {
	token := strings.TrimSpace(os.Getenv("KODAMA_EVAL_TOKEN"))
	if token == "" && isLoopback(a.client.API) {
		token = localEvalToken
	}
	if token == "" {
		return nil, fail(ExitUnauth, "set KODAMA_EVAL_TOKEN to kodama-api's eval token for --env %s", a.env)
	}
	hc := &http.Client{Timeout: timeout}
	if a.client.HTTP != nil {
		hc.Transport = a.client.HTTP.Transport
	}
	return &Client{API: a.client.API, Token: token, HTTP: hc}, nil
}

func isLoopback(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

type embeddingGroup struct {
	Model string `json:"model"`
	Dim   int    `json:"dim"`
	Pages int    `json:"pages"`
}

type embeddingStats struct {
	Pages    int              `json:"pages"`
	Embedded int              `json:"embedded"`
	Missing  int              `json:"missing"`
	Groups   []embeddingGroup `json:"groups"`
}

func (st embeddingStats) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "pages         %d\n", st.Pages)
	fmt.Fprintf(&b, "embedded      %d\n", st.Embedded)
	for _, g := range st.Groups {
		model := g.Model
		if model == "" {
			model = "(unnamed)"
		}
		fmt.Fprintf(&b, "  %s, %d dimensions: %d pages\n", model, g.Dim, g.Pages)
	}
	fmt.Fprintf(&b, "no embedding  %d\n", st.Missing)
	return b.String()
}

func (a *app) memorome(args []string) error {
	if len(args) == 0 {
		return fail(ExitUsage, "memorome requires status or reembed")
	}
	switch args[0] {
	case "status":
		return a.memoromeStatus(args[1:])
	case "reembed":
		return a.memoromeReembed(args[1:])
	default:
		return fail(ExitUsage, "unknown memorome command %q", args[0])
	}
}

func memoromePath(slug, rest string) string {
	return "/v1/eval/memorome/" + url.PathEscape(slug) + rest
}

// memoromeStatus prints which embedding models wrote a presence's vectors.
func (a *app) memoromeStatus(args []string) error {
	fs := a.flags("memorome status")
	slug := fs.String("presence", "", "presence slug")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if *slug == "" {
		return fail(ExitUsage, "memorome status requires --presence")
	}
	c, err := a.evalClient(60 * time.Second)
	if err != nil {
		return err
	}
	var res struct {
		Slug            string         `json:"slug"`
		ConfiguredModel string         `json:"configured_model"`
		ModelError      string         `json:"configured_model_error,omitempty"`
		Stats           embeddingStats `json:"stats"`
	}
	if err := c.JSON(a.ctx, http.MethodGet, c.API, memoromePath(*slug, "/embeddings"), nil, &res); err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "presence      %s\n", res.Slug)
	b.WriteString(res.Stats.text())
	switch {
	case res.ModelError != "":
		fmt.Fprintf(&b, "configured    unavailable: %s\n", res.ModelError)
	default:
		fmt.Fprintf(&b, "configured    %s\n", res.ConfiguredModel)
		if n := pagesOffModel(res.Stats, res.ConfiguredModel); n > 0 {
			fmt.Fprintf(&b, "%d pages are not embedded with %s; run: kdctl memorome reembed --presence %s\n", n, res.ConfiguredModel, res.Slug)
		}
	}
	return a.emit(res, b.String())
}

func pagesOffModel(st embeddingStats, model string) int {
	n := st.Pages
	for _, g := range st.Groups {
		if g.Model == model {
			n -= g.Pages
		}
	}
	return n
}

type reembedStep struct {
	Model     string         `json:"model"`
	Dim       int            `json:"dim"`
	Embedded  int            `json:"embedded"`
	Remaining int            `json:"remaining"`
	Done      bool           `json:"done"`
	Next      string         `json:"next,omitempty"`
	Stats     embeddingStats `json:"stats"`
}

// memoromeReembed embeds a presence's pages with the model kodama-api is
// configured with, in steps, so a memorome compiled with a local embedding
// model can be searched with the hosted one.
func (a *app) memoromeReembed(args []string) error {
	fs := a.flags("memorome reembed")
	slug := fs.String("presence", "", "presence slug")
	all := fs.Bool("all", false, "embed every page again, not only pages from another model")
	batch := fs.Int("batch", 100, "pages per request")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if *slug == "" {
		return fail(ExitUsage, "memorome reembed requires --presence")
	}
	if *batch < 1 || *batch > 1000 {
		return fail(ExitUsage, "--batch must be between 1 and 1000")
	}
	c, err := a.evalClient(15 * time.Minute)
	if err != nil {
		return err
	}
	total := 0
	var step reembedStep
	for {
		q := url.Values{"limit": {fmt.Sprint(*batch)}}
		if *all {
			q.Set("all", "1")
			q.Set("after", step.Next)
		}
		step = reembedStep{Next: step.Next}
		if err := c.JSON(a.ctx, http.MethodPost, c.API, memoromePath(*slug, "/reembed?"+q.Encode()), nil, &step); err != nil {
			if total > 0 {
				fmt.Fprintf(a.io.Err, "stopped after %d pages; run the command again to continue\n", total)
			}
			return err
		}
		total += step.Embedded
		if step.Done {
			break
		}
		if step.Embedded == 0 {
			return fail(ExitFailure, "re-embed made no progress with %d pages remaining", step.Remaining)
		}
		if !a.json {
			fmt.Fprintf(a.io.Err, "embedded %d, %d remaining\n", total, step.Remaining)
		}
	}
	out := map[string]any{"slug": *slug, "model": step.Model, "dim": step.Dim, "embedded": total, "stats": step.Stats}
	var b strings.Builder
	fmt.Fprintf(&b, "embedded %d pages of %s with %s (%d dimensions)\n", total, *slug, step.Model, step.Dim)
	b.WriteString(step.Stats.text())
	return a.emit(out, b.String())
}
