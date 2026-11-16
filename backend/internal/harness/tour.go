// cspell:words kaisas missingkey

package harness

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/genai"
	"gopkg.in/yaml.v3"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

// The "how it works" tour, built for the Slush booth (17 Nov 2026). A
// listener says "show me how it works", or anything like it, and Kodama walks
// through its four layers (docs/13-glossary.md, "L0–L3 and KDL") one beat per
// turn, each ending "Shall I go on?". "Go on" or "next" plays the next beat;
// any other question leaves the tour, and asking for it again picks up where
// it stopped.
//
// The beats are data: tours/<presence slug>.yaml. A presence without a file
// has no tour, runs no tour classifier, and is unchanged. A beat is spoken as
// written, with no model call, and goes through the same output guards,
// history, trace and screen as any reply.

// tourToolName names a beat on the turn: its tool call record, its trace
// event and the session event the platform shows live.
const tourToolName = "explain_how_it_works"

// tourMessageType is a beat's card on the listener's screen
// (apps/listener/lib/service/listener_live.dart). {"clear": "true"} takes it
// away when the tour is left.
const tourMessageType = "reveal.tour"

//go:embed tours/*.yaml
var tourFS embed.FS

type tourScript struct {
	Presence string     `yaml:"presence"`
	Beats    []tourBeat `yaml:"beats"`
}

type tourBeat struct {
	Layer string `yaml:"layer"`
	Name  string `yaml:"name"`
	// Pages are the compiled pages the beat stands on: cited on the turn and
	// shown to the uncited-claim guard as its evidence.
	Pages []string `yaml:"pages"`
	Say   string   `yaml:"say"`
	// SayAfterAnswer replaces Say once this session has answered from a page.
	SayAfterAnswer string   `yaml:"say_after_answer"`
	Card           []string `yaml:"card"`
}

// tourLineData is what a beat's say and card templates may use.
type tourLineData struct {
	// Listener is the signed-in listener's name, empty when unnamed.
	Listener string
	// Asked is the title of the last page this session answered from, as
	// spoken ("Founding the mill, 1986"); AskedTitle as written; AskedPath
	// its path. All empty before the first cited answer.
	Asked, AskedTitle, AskedPath string
}

// loadTourScript reads tours/<slug>.yaml. A presence without one has no tour
// (nil, nil).
func loadTourScript(slug string) (*tourScript, error) {
	if slug == "" || strings.ContainsAny(slug, `/\.`) {
		return nil, nil
	}
	b, err := tourFS.ReadFile("tours/" + slug + ".yaml")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseTourScript(slug, b)
}

func parseTourScript(slug string, b []byte) (*tourScript, error) {
	var s tourScript
	if err := yaml.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("tour %s: %w", slug, err)
	}
	if s.Presence != slug {
		return nil, fmt.Errorf("tour %s: the file is for presence %q", slug, s.Presence)
	}
	if len(s.Beats) == 0 {
		return nil, fmt.Errorf("tour %s: no beats", slug)
	}
	sample := tourLineData{Listener: "Kaisa", Asked: "Founding the mill, 1986", AskedTitle: "Founding the mill (1986)", AskedPath: "compiled/events/founding-1986.md"}
	for i, beat := range s.Beats {
		if beat.Layer == "" || beat.Name == "" || strings.TrimSpace(beat.Say) == "" {
			return nil, fmt.Errorf("tour %s: beat %d needs layer, name and say", slug, i+1)
		}
		for _, d := range []tourLineData{{}, sample} {
			if _, _, _, err := beat.render(d); err != nil {
				return nil, fmt.Errorf("tour %s: beat %d: %w", slug, i+1, err)
			}
		}
	}
	return &s, nil
}

// render fills the beat's line and card. tied reports that the line names the
// page this session last answered from.
func (b tourBeat) render(d tourLineData) (say string, card []string, tied bool, err error) {
	src := b.Say
	if d.AskedPath != "" && b.SayAfterAnswer != "" {
		src, tied = b.SayAfterAnswer, true
	}
	if say, err = renderTourText(src, d); err != nil {
		return "", nil, false, err
	}
	for _, line := range b.Card {
		text, err := renderTourText(line, d)
		if err != nil {
			return "", nil, false, err
		}
		if text != "" {
			card = append(card, text)
		}
	}
	return say, card, tied, nil
}

func renderTourText(src string, d tourLineData) (string, error) {
	t, err := template.New("tour").Option("missingkey=error").Parse(src)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, d); err != nil {
		return "", err
	}
	return strings.Join(strings.Fields(buf.String()), " "), nil
}

// spokenTitle reads a page title aloud: "Declining the offer to buy the mill
// (2009)" becomes "Declining the offer to buy the mill, 2009".
func spokenTitle(title string) string {
	title = strings.ReplaceAll(title, " — ", ", ")
	title = strings.ReplaceAll(title, "–", " to ")
	title = strings.ReplaceAll(title, " (", ", ")
	title = strings.ReplaceAll(title, "(", "")
	title = strings.ReplaceAll(title, ")", "")
	return strings.Join(strings.Fields(title), " ")
}

// tourState is one session's place in the tour. Turns run one at a time, but
// the speech gate's check runs beside the addressing classifier, so it is
// guarded.
type tourState struct {
	once   sync.Once
	script *tourScript

	mu sync.Mutex
	// next is the beat the next request plays: 0 until a beat has played,
	// and again after the last one.
	next int
	// open is set while the last answered turn was a beat that asked to go
	// on, so "go on" or "yes" plays the next one.
	open bool
	// card is set while a beat's card is on the listener's screen.
	card bool
	// check is the speech gate's verdict on the last chunk, handed to the
	// turn that dispatches exactly that text.
	check *tourCheck
}

// tourScript is this presence's tour, loaded once per session; nil when it
// has none.
func (vs *VoiceSession) tourScript() *tourScript {
	vs.tour.once.Do(func() {
		s, err := loadTourScript(vs.deps.PresenceSlug)
		if err != nil {
			slog.Error("tour script", "presence", vs.deps.PresenceSlug, "err", err)
		}
		vs.tour.script = s
	})
	return vs.tour.script
}

// tourCheck is whether one transcription asks for the tour or to go on with
// it. A rule decides at once; otherwise the tour classifier runs in the
// background, beside the speech gate.
type tourCheck struct {
	text   string
	byRule bool
	done   chan struct{}
	want   bool
}

// ruled reports a request a rule recognised: no model call is needed to
// know it is for Kodama.
func (c *tourCheck) ruled() bool { return c != nil && c.byRule && c.want }

// tourVerdictWait bounds the wait for the tour classifier. A slow or failed
// call must not hold up an ordinary answer: past it, the text is not a tour
// request.
const tourVerdictWait = 2 * time.Second

// wanted waits for the verdict, at most tourVerdictWait.
func (c *tourCheck) wanted() bool {
	if c == nil {
		return false
	}
	select {
	case <-c.done:
		return c.want
	case <-time.After(tourVerdictWait):
		return false
	}
}

// startTourCheck starts deciding whether text asks for the tour. nil when
// this session has no tour. The speech gate calls it, so a tour request is
// answered even though the gate files questions about the product as room
// talk; the turn that dispatches the same text reuses the verdict.
func (vs *VoiceSession) startTourCheck(ctx context.Context, text string) *tourCheck {
	if vs.role != "listener" || vs.tourScript() == nil {
		return nil
	}
	c := &tourCheck{text: text, done: make(chan struct{})}
	if rule := vs.tourRule(text); rule != "" {
		c.byRule, c.want = true, true
		close(c.done)
		vs.traceTourRule(ctx, text, rule)
		vs.dropSpeculationFor(text)
	} else {
		// The speech gate's context ends when the gate does, and the turn
		// may still want this verdict after that.
		bg := context.WithoutCancel(ctx)
		go func() {
			defer close(c.done)
			c.want = vs.classifyTour(bg, text)
			if c.want {
				vs.dropSpeculationFor(text)
			}
		}()
	}
	vs.tour.mu.Lock()
	vs.tour.check = c
	vs.tour.mu.Unlock()
	return c
}

// dropSpeculationFor stops the reply being prepared for text: a tour beat
// needs no model call.
func (vs *VoiceSession) dropSpeculationFor(text string) {
	vs.specMu.Lock()
	defer vs.specMu.Unlock()
	if vs.spec != nil && vs.spec.text == text {
		vs.dropSpeculationLocked("tour beat")
	}
}

// tourWanted is the verdict for the text a turn dispatches: the speech
// gate's, when it checked exactly this text, or a fresh check (text turns,
// "answer anyway", a turn of several chunks).
func (vs *VoiceSession) tourWanted(ctx context.Context, turnText string) bool {
	vs.tour.mu.Lock()
	c := vs.tour.check
	vs.tour.check = nil
	vs.tour.mu.Unlock()
	if c == nil || c.text != turnText {
		c = vs.startTourCheck(ctx, turnText)
		vs.tour.mu.Lock()
		vs.tour.check = nil
		vs.tour.mu.Unlock()
	}
	return c.wanted()
}

// Rules for the plain requests, so the words on the stage card never depend
// on a model call. Paraphrases go to the tour classifier.
var (
	tourLead   = `(?:(?:ok|okay|so|now|and|well|right|alright|all right|hey|hi|hello|kodama|aina|please|then|um|uh|oh|great|cool|thanks|thank you)\s+)*`
	tourPolite = `(?:(?:can|could|would|will) you\s+)?(?:please\s+)?`
	tourWhat   = `(?:it|this|that|you|kodama|this thing|the whole thing|all this|this all|the system|everything)`
	tourTail   = `(?:\s+(?:please|then|now|kodama|aina|again|exactly|actually|for us|for me))*`
	tourAskRE  = regexp.MustCompile(`^` + tourLead + tourPolite + `(?:` +
		`(?:show|tell|explain to|explain|walk|take)\s+(?:me|us|them|everyone|him|her|people)?\s*(?:through\s+)?how\s+` + tourWhat + `\s+(?:all\s+)?(?:works?|worked)` +
		`|how\s+(?:does|do)\s+` + tourWhat + `\s+(?:actually\s+|really\s+|even\s+|all\s+)?work` +
		`|(?:show|tell|explain|walk)\s+(?:me|us)?\s*(?:through\s+)?(?:the|your)\s+layers` +
		`|what are (?:the|your) layers` +
		`)` + tourTail + `$`)

	// A reply to "Shall I go on?" that only agrees: at least one word of
	// assent, padded with reactions. "Yes, but what's a void?" is a question.
	tourAssent  = `(?:yes|yeah|yep|yup|sure|ok|okay|alright|all right|please|go on|go ahead|go|carry on|keep going|continue|next|next one|the next one|next layer|the next layer|next part|and then|and next|tell me more|more|absolutely|of course|definitely|please do|why not|go for it|let's hear it|let's go|on you go|i'd like that|i would like that)`
	tourPadding = `(?:great|cool|good|nice|perfect|interesting|wow|oh|and|so|kodama|aina|thanks|thank you|right|then|mhm|mm hmm|uh huh|fine|lovely)`
	tourGoOnRE  = regexp.MustCompile(`^(?:` + tourPadding + `\s+)*` + tourAssent + `(?:\s+(?:` + tourAssent + `|` + tourPadding + `))*$`)
)

var tourNonWord = regexp.MustCompile(`[^\p{L}\p{N}' ]+`)

func normalizeTourText(text string) string {
	t := strings.ToLower(strings.ReplaceAll(text, "’", "'"))
	t = strings.ReplaceAll(t, "-", " ")
	t = tourNonWord.ReplaceAllString(t, " ")
	return strings.Join(strings.Fields(t), " ")
}

// tourRule is "ask" for a plain request for the tour, "go_on" for assent
// while a beat waits for an answer, and "" otherwise.
func (vs *VoiceSession) tourRule(text string) string {
	t := normalizeTourText(text)
	if tourAskRE.MatchString(t) {
		return "ask"
	}
	vs.tour.mu.Lock()
	open := vs.tour.open
	vs.tour.mu.Unlock()
	if open && tourGoOnRE.MatchString(t) {
		return "go_on"
	}
	return ""
}

func (vs *VoiceSession) traceTourRule(ctx context.Context, text, rule string) {
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.tour", trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
		attribute.String("kodama.classifier.verdict", "tour"),
		attribute.String("kodama.classifier.rule", rule),
	))
	defer span.End()
	telemetry.AttachIO(ctx, map[string]any{"transcript": text}, map[string]any{"tour": true, "rule": rule})
}

// classifyTour asks the tour classifier. A failure is logged and counts as
// "not the tour": the turn goes on as any other.
func (vs *VoiceSession) classifyTour(ctx context.Context, text string) bool {
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.tour", trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := prompts.Classifier(prompts.ClassifierTour)
	if err != nil {
		telemetry.Fail(span, err)
		return false
	}
	verdict, err := vs.finishClassify(ctx, span, prompts.ClassifierTour, prompt, vs.tourClassifierInput(text),
		map[string]any{"transcript": text}, nil, func(v string) (any, error) {
			return map[string]any{"tour": tourVerdict(v)}, nil
		})
	if err != nil {
		slog.Warn("tour classifier failed, answering as usual", "session", vs.sessionID, "err", err)
		return false
	}
	return tourVerdict(verdict)
}

func tourVerdict(v string) bool {
	return strings.HasPrefix(strings.ToLower(strings.Trim(strings.TrimSpace(v), `"'.`)), "tour")
}

// tourClassifierInput is the classifier's user message: the last reply, and
// whether it was a beat waiting for an answer.
func (vs *VoiceSession) tourClassifierInput(text string) string {
	last := vs.recentExchange()
	vs.tour.mu.Lock()
	open, next := vs.tour.open, vs.tour.next
	vs.tour.mu.Unlock()
	var b strings.Builder
	if reply := strings.TrimSpace(last.Reply); reply != "" {
		fmt.Fprintf(&b, "Last reply: %q\n", clip(reply, 400))
	} else {
		b.WriteString("Last reply: (none)\n")
	}
	if open {
		fmt.Fprintf(&b, "The last reply was part %d of the walk-through and asked whether to go on.\n", next)
	}
	fmt.Fprintf(&b, "Transcription: %q", text)
	return b.String()
}

// tourTurn is this turn's reply when turnText asks for the tour or to go on
// with it: the next beat, as written. ok is false for any other turn, which
// also leaves the tour and takes its card off the screen.
func (vs *VoiceSession) tourTurn(ctx context.Context, turnText string) (out TurnOutcome, ok bool) {
	script := vs.tourScript()
	if vs.role != "listener" || script == nil {
		return TurnOutcome{}, false
	}
	want := vs.tourWanted(ctx, turnText)
	st := &vs.tour
	st.mu.Lock()
	if !want {
		clearCard := st.card
		st.open, st.card = false, false
		st.mu.Unlock()
		if clearCard {
			vs.publishJSON(map[string]string{"type": tourMessageType, "clear": "true"})
		}
		return TurnOutcome{}, false
	}
	n := len(script.Beats)
	i := st.next % n
	st.next = (i + 1) % n
	st.open = i+1 < n
	st.mu.Unlock()

	ctx, span := telemetry.Tracer().Start(ctx, "kodama.tour", trace.WithAttributes(
		attribute.String("kodama.operation", "tour"),
	))
	defer span.End()
	beat := script.Beats[i]
	d := vs.tourLineData(ctx, script)
	say, card, tied, err := beat.render(d)
	if err != nil || say == "" {
		// The script was checked when it loaded; answer as usual.
		telemetry.Fail(span, fmt.Errorf("tour beat %d: %w", i+1, err))
		return TurnOutcome{}, false
	}
	pages := append([]string(nil), beat.Pages...)
	if tied {
		pages = append([]string{d.AskedPath}, pages...)
	}
	args := map[string]any{
		"beat":  i + 1,
		"of":    n,
		"layer": beat.Layer,
		"name":  beat.Name,
		"pages": pages,
		"card":  card,
	}
	out = TurnOutcome{
		Reply:     say,
		RawReply:  say,
		Segments:  []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: say}},
		CitePaths: pages,
		ReadPaths: pages,
		ToolCalls: []ToolCallRecord{{Name: tourToolName, Args: args}},
		Events: []LoopEvent{
			{Type: loopEventToolCall, Name: tourToolName, Args: args},
			{Type: loopEventToolResult, Name: tourToolName, Result: map[string]any{"results": vs.tourHits(ctx, pages)}},
			{Type: loopEventLLMText, Text: say},
		},
	}
	span.SetAttributes(
		attribute.String("kodama.tour.layer", beat.Layer),
		attribute.Int("kodama.tour.beat", i+1),
	)
	telemetry.AttachIO(ctx, map[string]any{"user": turnText}, map[string]any{"beat": i + 1, "layer": beat.Layer, "reply": say, "pages": pages})
	if vs.turnSpan != nil {
		vs.turnSpan.SetAttributes(
			attribute.String("kodama.tour.layer", beat.Layer),
			attribute.Int("kodama.tour.beat", i+1),
		)
	}
	vs.publishToolCalled(tourToolName, args)
	if err := vs.appendTourExchange(ctx, turnText, say); err != nil {
		slog.Warn("tour beat not added to the conversation history", "session", vs.sessionID, "err", err)
	}
	slog.Info("tour beat", "session", vs.sessionID, "beat", i+1, "layer", beat.Layer, "tied", tied)
	return out, true
}

// tourLineData fills the template fields from this session: the listener's
// name and the last page an answer came from.
func (vs *VoiceSession) tourLineData(ctx context.Context, script *tourScript) tourLineData {
	d := tourLineData{Listener: strings.TrimSpace(vs.deps.ListenerName)}
	own := map[string]bool{}
	for _, beat := range script.Beats {
		for _, p := range beat.Pages {
			own[p] = true
		}
	}
	for i := len(vs.evidencePaths) - 1; i >= 0; i-- {
		p := vs.evidencePaths[i]
		if own[p] || !tourAnswerPage(p) {
			continue
		}
		d.AskedPath = p
		d.AskedTitle = vs.tourPageTitle(ctx, p)
		d.Asked = spokenTitle(d.AskedTitle)
		break
	}
	return d
}

// tourAnswerPage is a page an answer about her life comes from: not a void,
// her voice, the brief, or Kodama's own notes.
func tourAnswerPage(p string) bool {
	p = strings.TrimPrefix(p, "/")
	if p == "compiled/synthesis/current.md" {
		return false
	}
	for _, dir := range []string{"compiled/events/", "compiled/entities/", "compiled/themes/", "compiled/synthesis/"} {
		if strings.HasPrefix(p, dir) {
			return true
		}
	}
	return false
}

func (vs *VoiceSession) tourPageTitle(ctx context.Context, p string) string {
	sc := vs.sessionContext()
	if sc.MemoromePages != nil {
		if page, err := sc.MemoromePages.Get(ctx, sc.PresenceID, p); err == nil && page != nil && strings.TrimSpace(page.Title) != "" {
			return strings.TrimSpace(page.Title)
		}
	}
	stem := strings.ReplaceAll(strings.TrimSuffix(path.Base(p), ".md"), "-", " ")
	if stem == "" {
		return p
	}
	return strings.ToUpper(stem[:1]) + stem[1:]
}

// tourHits are the beat's pages as the guards read evidence: each page with
// the start of its text.
func (vs *VoiceSession) tourHits(ctx context.Context, pages []string) []map[string]any {
	sc := vs.sessionContext()
	hits := make([]map[string]any, 0, len(pages))
	for _, p := range pages {
		excerpt, err := cappedPage(ctx, sc, p, uncitedExcerptRunes)
		if err != nil {
			excerpt = ""
		}
		hits = append(hits, map[string]any{"path": p, "excerpt": excerpt, "score": 1.0})
	}
	return hits
}

// tourCard is the reveal.tour message for a turn, and whether the turn is a
// beat at all. A beat shows its layer, never a family photo; a beat a guard
// replaced shows nothing.
func (vs *VoiceSession) tourCard(out *TurnOutcome) (map[string]string, bool) {
	if out == nil {
		return nil, false
	}
	for _, call := range out.ToolCalls {
		if call.Name != tourToolName {
			continue
		}
		if strings.TrimSpace(out.Reply) == "" || (out.Gate.Output != "" && out.Gate.Output != guardrails.GateAllow) {
			return nil, true
		}
		vs.tour.mu.Lock()
		vs.tour.card = true
		vs.tour.mu.Unlock()
		return map[string]string{
			"type":  tourMessageType,
			"beat":  argString(call.Args["beat"]),
			"of":    argString(call.Args["of"]),
			"layer": argString(call.Args["layer"]),
			"name":  argString(call.Args["name"]),
			"lines": strings.Join(argStrings(call.Args["card"]), "\n"),
			"pages": strings.Join(argStrings(call.Args["pages"]), "\n"),
		}, true
	}
	return nil, false
}

func argString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case float64:
		return strconv.Itoa(int(x))
	default:
		return ""
	}
}

func argStrings(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// friendAgentName is the friend agent's name (session.go): ADK reads events
// by that author as the model's own turns.
const friendAgentName = "kodama-friend"

// appendTourExchange writes the listener's line and the beat into the
// conversation history the friend reads, so a later "what was that page?"
// has them. storeGuardedReply then swaps in the reply the guards let out.
func (vs *VoiceSession) appendTourExchange(ctx context.Context, user, reply string) error {
	h := vs.deps.Handler
	if h == nil || h.sessionSvc == nil {
		return nil
	}
	svc, app := h.sessionSvc, adkAppForRole(vs.role)
	var sess adksession.Session
	resp, err := svc.Get(ctx, &adksession.GetRequest{AppName: app, UserID: "recipient", SessionID: vs.sessionID})
	switch {
	case errors.Is(err, adksession.ErrNotFound) || (err == nil && (resp == nil || resp.Session == nil)):
		created, err := svc.Create(ctx, &adksession.CreateRequest{AppName: app, UserID: "recipient", SessionID: vs.sessionID})
		if err != nil {
			return fmt.Errorf("tour history: create: %w", err)
		}
		sess = created.Session
	case err != nil:
		return fmt.Errorf("tour history: get: %w", err)
	default:
		sess = resp.Session
	}
	invocation := fmt.Sprintf("tour-%d", time.Now().UnixNano())
	for _, line := range []struct {
		author string
		role   genai.Role
		text   string
	}{
		{"user", genai.RoleUser, user},
		{friendAgentName, genai.RoleModel, reply},
	} {
		ev := adksession.NewEvent(ctx, invocation)
		ev.Author = line.author
		ev.LLMResponse = adkmodel.LLMResponse{Content: genai.NewContentFromText(line.text, line.role)}
		if err := svc.AppendEvent(ctx, sess, ev); err != nil {
			return fmt.Errorf("tour history: append: %w", err)
		}
	}
	return nil
}
