// cspell:words Aina Ainoa Kajsa

package harness

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"github.com/aenimalabs/kodama/internal/prompts"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// kodamaName is what a listener may call the presence when it has no
// display name, and what it also answers to when it has one.
const kodamaName = "Kodama"

// exchange is the last answered listener turn and the reply that went out,
// or what the presence said unprompted (its greeting, a nudge), with no
// User. The addressing gate shows it to the classifier, so a follow-up to
// what the presence just said reads as addressed.
type exchange struct {
	User  string
	Reply string
}

func (vs *VoiceSession) noteExchange(user, reply string) {
	if strings.TrimSpace(reply) == "" {
		return
	}
	vs.mu.Lock()
	vs.lastExchange = exchange{User: user, Reply: reply}
	vs.mu.Unlock()
}

func (vs *VoiceSession) recentExchange() exchange {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return vs.lastExchange
}

// presenceNames is the display name (or Kodama) and its likely
// speech-to-text spellings, plus Kodama when the presence has a name.
func (vs *VoiceSession) presenceNames() []string {
	name := strings.TrimSpace(vs.donorName)
	if name == "" {
		return []string{kodamaName}
	}
	names := append([]string{name}, sttNameVariants(name)...)
	if !strings.EqualFold(name, kodamaName) {
		names = append(names, kodamaName)
	}
	return names
}

// addressingView is the classifier's context for one transcription.
func (vs *VoiceSession) addressingView(text string) prompts.AddressingView {
	view := prompts.AddressingView{
		Presence:     kodamaName,
		Listener:     strings.TrimSpace(vs.deps.ListenerName),
		Relationship: strings.TrimSpace(vs.deps.ListenerRelationship),
		Transcript:   text,
	}
	if name := strings.TrimSpace(vs.donorName); name != "" {
		view.Presence = name
		view.PresenceVariants = sttNameVariants(name)
		if !strings.EqualFold(name, kodamaName) {
			view.AlsoCalled = kodamaName
		}
	}
	if view.Listener != "" {
		view.ListenerVariants = sttNameVariants(view.Listener)
	}
	last := vs.recentExchange()
	view.LastUser = clip(last.User, 400)
	view.LastReply = clip(last.Reply, 400)
	return view
}

// classifyAddressing decides whether a listener's speech needs a reply.
// Direct address by name ("ask Aino", "Aino, ...") is answered without a
// model call. Everything else goes to the addressing classifier with the
// presence and listener names and the last exchange.
func (vs *VoiceSession) classifyAddressing(ctx context.Context, text string) (string, error) {
	view := vs.addressingView(text)
	input := map[string]any{
		"transcript": text,
		"presence":   view.Presence,
		"listener":   view.Listener,
		"last_user":  view.LastUser,
		"last_reply": view.LastReply,
	}
	if directlyAddressed(text, vs.presenceNames()) {
		ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.addressing", trace.WithAttributes(
			attribute.String("kodama.operation", "classifier"),
			attribute.String("kodama.classifier.verdict", "respond"),
			attribute.String("kodama.classifier.rule", "named"),
		))
		defer span.End()
		telemetry.AttachIO(ctx, input, map[string]any{"respond": true, "rule": "named"})
		return "respond", nil
	}
	return vs.askAddressingModel(ctx, view, input)
}

// askAddressingModel runs the addressing classifier on view, with no
// by-name shortcut.
func (vs *VoiceSession) askAddressingModel(ctx context.Context, view prompts.AddressingView, input map[string]any) (string, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "kodama.classifier.addressing", trace.WithAttributes(
		attribute.String("kodama.operation", "classifier"),
	))
	defer span.End()
	prompt, err := prompts.Classifier(prompts.ClassifierAddressing)
	if err != nil {
		telemetry.Fail(span, err)
		return "", err
	}
	user, err := prompts.RenderAddressing(view)
	if err != nil {
		telemetry.Fail(span, err)
		return "", err
	}
	return vs.finishClassify(ctx, span, prompts.ClassifierAddressing, prompt, user, input, nil, func(verdict string) (any, error) {
		return map[string]any{"respond": addressingWantsReply(verdict)}, nil
	})
}

// directlyAddressed reports speech that puts something to the presence by
// name: "ask Aino", "hey Aino", "Aino, ..." at the start, or "..., Aino?" at
// the end. A bare mention ("Aino ran the mill") is left to the classifier,
// so a presenter talking about the presence does not force a reply.
func directlyAddressed(text string, names []string) bool {
	if len(names) == 0 {
		return false
	}
	alts := make([]string, 0, len(names))
	for _, n := range names {
		if n = foldName(n); n != "" {
			alts = append(alts, regexp.QuoteMeta(n))
		}
	}
	if len(alts) == 0 {
		return false
	}
	name := `(?:` + strings.Join(alts, "|") + `)`
	folded := foldName(text)
	patterns := []string{
		`(?:^|[^\p{L}])(?:ask|asking|tell|hey|hi|hello|dear)\s+` + name + `(?:[^\p{L}]|$)`,
		`^[^\p{L}]*` + name + `\s*[,!?]`,
		`,\s*` + name + `\s*[?!.]*\s*$`,
	}
	for _, p := range patterns {
		if regexp.MustCompile(p).MatchString(folded) {
			return true
		}
	}
	return false
}

// sttNameVariants returns spellings speech-to-text commonly gives a name:
// a changed or added final vowel (Aino → Aina, Ainoa), -a → -er
// (Kaisa → Kaiser), i/j/y and s/z swaps (Kaisa → Kajsa). Short names get
// none: their variants are ordinary words too often.
func sttNameVariants(name string) []string {
	base := foldName(strings.TrimSpace(name))
	runes := []rune(base)
	if len(runes) < 4 || strings.ContainsFunc(base, func(r rune) bool { return !unicode.IsLetter(r) }) {
		return nil
	}
	seen := map[string]bool{base: true}
	var out []string
	add := func(v string) {
		if v == "" || seen[v] {
			return
		}
		seen[v] = true
		out = append(out, titleName(v))
	}
	last := runes[len(runes)-1]
	stem := string(runes[:len(runes)-1])
	if isVowel(last) {
		for _, v := range []string{"a", "e", "i", "o"} {
			add(stem + v)
		}
		add(base + "a")
		if last == 'a' {
			add(stem + "er")
		}
	} else {
		add(base + "a")
	}
	swaps := map[rune][]rune{'i': {'j', 'y'}, 'j': {'i', 'y'}, 'y': {'i', 'j'}, 's': {'z'}, 'z': {'s'}}
	for i, r := range runes {
		if i == 0 || i == len(runes)-1 {
			continue
		}
		for _, to := range swaps[r] {
			swapped := append([]rune(nil), runes...)
			swapped[i] = to
			add(string(swapped))
		}
	}
	return out
}

var nameFolds = strings.NewReplacer("ä", "a", "å", "a", "á", "a", "à", "a", "ö", "o", "ø", "o", "ó", "o", "ü", "u", "ú", "u", "é", "e", "è", "e", "í", "i")

func foldName(s string) string {
	return nameFolds.Replace(strings.ToLower(s))
}

func titleName(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func isVowel(r rune) bool {
	return strings.ContainsRune("aeiouy", r)
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
