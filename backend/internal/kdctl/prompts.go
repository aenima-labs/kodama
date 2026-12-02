package kdctl

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// The platform's prompt versions (/v1/admin/prompts). A version never changes
// once stored; `settings set prompts.<name>=N` is what puts one on a presence.

type promptListing struct {
	Name     string `json:"name"`
	Versions []int  `json:"versions"`
}

type promptMeta struct {
	Version   int       `json:"version"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

type promptVersion struct {
	Name      string    `json:"name"`
	Version   int       `json:"version"`
	Body      string    `json:"body"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

func (p promptVersion) meta() promptMeta {
	return promptMeta{Version: p.Version, CreatedBy: p.CreatedBy, CreatedAt: p.CreatedAt}
}

type promptSummary struct {
	promptListing
	Latest promptMeta `json:"latest"`
}

// promptContext is how many unchanged lines a prompt diff shows around a change.
const promptContext = 3

func (a *app) prompts(args []string) error {
	if len(args) == 0 {
		return fail(ExitUsage, "prompts requires list, show, diff, or add")
	}
	switch args[0] {
	case "list":
		return a.promptsList(args[1:])
	case "show":
		return a.promptsShow(args[1:])
	case "diff":
		return a.promptsDiff(args[1:])
	case "add":
		return a.promptsAdd(args[1:])
	default:
		return fail(ExitUsage, "unknown prompts command %q", args[0])
	}
}

// promptsList shows every name with its latest version, or with a name, every
// version of it. The listing carries only numbers, so who and when come from
// reading the versions themselves.
func (a *app) promptsList(args []string) error {
	fs := a.flags("prompts list")
	if err := fs.Parse(args); err != nil {
		return &ExitError{Code: ExitUsage}
	}
	if fs.NArg() > 1 {
		return fail(ExitUsage, "prompts list takes at most one name")
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	var listed struct {
		Prompts []promptListing `json:"prompts"`
	}
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, "/v1/admin/prompts", nil, &listed); err != nil {
		return err
	}
	var b strings.Builder
	if name := fs.Arg(0); name != "" {
		for _, l := range listed.Prompts {
			if l.Name != name {
				continue
			}
			versions := make([]promptMeta, 0, len(l.Versions))
			for _, v := range l.Versions {
				p, err := a.getPrompt(name, v)
				if err != nil {
					return err
				}
				versions = append(versions, p.meta())
				fmt.Fprintf(&b, "v%d  %s  %s\n", p.Version, stamp(p.CreatedAt), p.CreatedBy)
			}
			return a.emit(map[string]any{"name": name, "versions": versions}, b.String())
		}
		return fail(ExitNotFound, "prompt %q not found", name)
	}
	summaries := make([]promptSummary, 0, len(listed.Prompts))
	for _, l := range listed.Prompts {
		p, err := a.getPrompt(l.Name, 0)
		if err != nil {
			return err
		}
		summaries = append(summaries, promptSummary{promptListing: l, Latest: p.meta()})
		numbers := make([]string, len(l.Versions))
		for i, v := range l.Versions {
			numbers[i] = strconv.Itoa(v)
		}
		fmt.Fprintf(&b, "%s  latest v%d  %s  %s  (versions %s)\n",
			l.Name, p.Version, stamp(p.CreatedAt), p.CreatedBy, strings.Join(numbers, ", "))
	}
	return a.emit(map[string]any{"prompts": summaries}, b.String())
}

// promptsShow prints one version's text, the latest by default. Only the text
// goes to stdout, so it can be redirected to a file, edited, and added.
func (a *app) promptsShow(args []string) error {
	fs := a.flags("prompts show")
	version := fs.Int("version", 0, "version number (default: the latest)")
	name, err := promptName(fs, args)
	if err != nil {
		return err
	}
	if *version < 0 {
		return fail(ExitUsage, "--version must be a positive integer")
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	p, err := a.getPrompt(name, *version)
	if err != nil {
		return err
	}
	if !a.json {
		fmt.Fprintf(a.io.Err, "%s v%d  %s  %s\n", p.Name, p.Version, stamp(p.CreatedAt), p.CreatedBy)
	}
	return a.emit(p, p.Body)
}

func (a *app) promptsDiff(args []string) error {
	fs := a.flags("prompts diff")
	fromV := fs.Int("from", 0, "version number (default: the one before --to)")
	toV := fs.Int("to", 0, "version number (default: the latest)")
	name, err := promptName(fs, args)
	if err != nil {
		return err
	}
	if *fromV < 0 || *toV < 0 {
		return fail(ExitUsage, "--from and --to must be positive integers")
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	to, err := a.getPrompt(name, *toV)
	if err != nil {
		return err
	}
	previous := *fromV
	if previous == 0 {
		previous = to.Version - 1
		if previous < 1 {
			return fail(ExitFailure, "%s v%d has no earlier version; pass --from", name, to.Version)
		}
	}
	from, err := a.getPrompt(name, previous)
	if err != nil {
		return err
	}
	diff := hunks(unifiedDiff(
		fmt.Sprintf("%s v%d", name, from.Version),
		fmt.Sprintf("%s v%d", name, to.Version),
		from.Body, to.Body), promptContext)
	return a.emit(map[string]any{"name": name, "from": from.Version, "to": to.Version, "diff": diff}, diff)
}

// promptsAdd stores a file as the next version. The platform trims the text
// and keeps the latest version when it already reads the same.
func (a *app) promptsAdd(args []string) error {
	fs := a.flags("prompts add")
	file := fs.String("file", "", "file with the prompt text (- reads stdin)")
	name, err := promptName(fs, args)
	if err != nil {
		return err
	}
	if *file == "" {
		return fail(ExitUsage, "prompts add requires --file")
	}
	var raw []byte
	switch {
	case *file != "-":
		raw, err = os.ReadFile(*file)
	case a.io.In != nil:
		raw, err = io.ReadAll(a.io.In)
	default:
		return fail(ExitFailure, "no stdin to read")
	}
	if err != nil {
		return fail(ExitFailure, "reading the prompt: %v", err)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return fail(ExitValidation, "the prompt text is empty")
	}
	if err := a.signedIn(); err != nil {
		return err
	}
	before, err := a.getPrompt(name, 0)
	var ee *ExitError
	if err != nil && !(errors.As(err, &ee) && ee.Code == ExitNotFound) {
		return err
	}
	var stored promptVersion
	body := map[string]string{"body": string(raw)}
	if err := a.client.JSON(a.ctx, http.MethodPost, a.client.Platform, "/v1/admin/prompts/"+url.PathEscape(name), body, &stored); err != nil {
		return err
	}
	created := stored.Version != before.Version
	text := fmt.Sprintf("added %s v%d", name, stored.Version)
	if !created {
		text = fmt.Sprintf("%s v%d already has this text; no new version", name, stored.Version)
	}
	return a.emit(struct {
		promptVersion
		Created bool `json:"created"`
	}{stored, created}, text)
}

// getPrompt reads one version; version 0 is the latest.
func (a *app) getPrompt(name string, version int) (promptVersion, error) {
	path := "/v1/admin/prompts/" + url.PathEscape(name)
	if version > 0 {
		path += "?version=" + strconv.Itoa(version)
	}
	var p promptVersion
	if err := a.client.JSON(a.ctx, http.MethodGet, a.client.Platform, path, nil, &p); err != nil {
		return promptVersion{}, err
	}
	return p, nil
}

// promptName parses `<name> [flags]` or `[flags] <name>`.
func promptName(fs *flag.FlagSet, args []string) (string, error) {
	name := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return "", &ExitError{Code: ExitUsage}
	}
	if name == "" && fs.NArg() == 1 {
		name = fs.Arg(0)
	} else if fs.NArg() != 0 {
		return "", fail(ExitUsage, "%s takes one prompt name", fs.Name())
	}
	if name == "" {
		return "", fail(ExitUsage, "%s requires a prompt name", fs.Name())
	}
	return name, nil
}

func stamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// hunks cuts a unifiedDiff down to its changes, with n unchanged lines around
// each and an @@ line saying where each piece starts. A diff with no changes
// comes back as it is.
func hunks(diff string, n int) string {
	lines := splitLines(diff)
	if len(lines) < 3 || !strings.HasPrefix(lines[0], "--- ") {
		return diff
	}
	body := lines[2:]
	keep := make([]bool, len(body))
	for i, line := range body {
		if strings.HasPrefix(line, " ") {
			continue
		}
		for j := max(0, i-n); j <= min(len(body)-1, i+n); j++ {
			keep[j] = true
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%s\n%s\n", lines[0], lines[1])
	oldLine, newLine := 1, 1
	for i := 0; i < len(body); {
		if !keep[i] {
			// Only unchanged lines are ever left out.
			oldLine++
			newLine++
			i++
			continue
		}
		var piece []string
		oldCount, newCount := 0, 0
		for ; i < len(body) && keep[i]; i++ {
			if !strings.HasPrefix(body[i], "+") {
				oldCount++
			}
			if !strings.HasPrefix(body[i], "-") {
				newCount++
			}
			piece = append(piece, body[i])
		}
		fmt.Fprintf(&out, "@@ -%s +%s @@\n%s\n",
			span(oldLine, oldCount), span(newLine, newCount), strings.Join(piece, "\n"))
		oldLine += oldCount
		newLine += newCount
	}
	return out.String()
}

// span is a hunk range. An empty one names the line before it, as diff does.
func span(start, count int) string {
	if count == 0 {
		start--
	}
	return fmt.Sprintf("%d,%d", start, count)
}
