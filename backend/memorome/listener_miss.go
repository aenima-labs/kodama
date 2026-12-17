package memorome

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/memorome/store"
)

// A listener miss is a question a listener asked that Kodama abstained on
// (docs/14-memorome.md §5). It is filed as a void in that listener's
// own folder, compiled/kodama/listeners/<listener>/voids/, so it stays with
// the listener's memory: a donor session, the donor's search and every other
// listener's session filter that folder out. The engine writes it, not the
// memorizer, when a listener-mode reply calls abstain.

// OriginListenerMiss is the void origin of a listener's unanswered question.
const OriginListenerMiss = "listener_miss"

// listenerMissSlugWords is how many words of the question name its page.
const listenerMissSlugWords = 8

// Words left out of a question's page name, so "So, where did she go to
// school?" and "Where did she go to school" share one page.
var listenerMissFillers = map[string]bool{
	"a": true, "an": true, "the": true, "so": true, "and": true, "but": true,
	"well": true, "oh": true, "um": true, "uh": true, "hmm": true, "ok": true, "okay": true,
	"please": true, "kodama": true, "hey": true, "hi": true, "just": true, "actually": true,
	"tell": true, "me": true, "about": true, "you": true, "know": true,
	"can": true, "could": true, "would": true, "do": true, "does": true, "did": true,
	"is": true, "was": true, "are": true, "were": true, "of": true, "to": true,
}

// ListenerMiss is one abstention in a listener session.
type ListenerMiss struct {
	ListenerID string
	// ListenerName is who asked, as the catalog names them.
	ListenerName string
	SessionID    string
	// Question is what the listener said in the turn Kodama abstained on.
	Question string
	// Reason is the abstain tool's reason, when the model gave one.
	Reason string
	When   time.Time
}

// ListenerMissQuestion is the part of a listener's turn that names the
// question: its last sentence that ends in "?", or the whole turn.
func ListenerMissQuestion(turn string) string {
	text := strings.Join(strings.Fields(turn), " ")
	var last string
	for _, s := range splitSentences(text) {
		if strings.HasSuffix(strings.TrimRight(strings.TrimSpace(s), `"'”’)]`), "?") {
			last = s
		}
	}
	if last != "" {
		return strings.TrimSpace(last)
	}
	return text
}

// ListenerMissPath is the void page for a question, inside the listener's own
// folder. The name is the question's words without fillers, so asking the same
// thing again finds the same page. It is "" when the question has no words.
func ListenerMissPath(listenerID, question string) string {
	var kept []string
	for _, w := range strings.Split(slugify(ListenerMissQuestion(question)), "-") {
		if w == "" || w == "page" || listenerMissFillers[w] {
			continue
		}
		kept = append(kept, w)
		if len(kept) == listenerMissSlugWords {
			break
		}
	}
	if strings.TrimSpace(listenerID) == "" || len(kept) == 0 {
		return ""
	}
	return store.ListenerCompiledPrefix(listenerID) + "voids/asked-" + strings.Join(kept, "-") + ".md"
}

// listenerMissWrites makes the read-modify-write of one void page atomic
// within a process.
var listenerMissWrites sync.Mutex

// RecordListenerMiss files m as an open listener_miss void, or adds it to the
// page an earlier miss on the same question made. donorRoot is the presence's
// folder ({memorome root}/{slug}); the page is stored and written there, and
// noted in the listener's log.md. It returns the page's path.
func RecordListenerMiss(ctx context.Context, pages store.MemoromePageStore, donorRoot, presenceID string, m ListenerMiss) (string, error) {
	question := ListenerMissQuestion(m.Question)
	relPath := ListenerMissPath(m.ListenerID, question)
	if relPath == "" {
		return "", errors.New("listener miss: no listener or no question")
	}
	if m.When.IsZero() {
		m.When = time.Now()
	}
	day := m.When.UTC().Format(time.DateOnly)
	source := "raw/transcripts/session-" + m.SessionID + ".md"

	listenerMissWrites.Lock()
	defer listenerMissWrites.Unlock()

	meta := map[string]any{}
	page, err := pages.Get(ctx, presenceID, relPath)
	switch {
	case err == nil:
		if meta, err = store.ParsePageMetadata(page.Metadata); err != nil {
			return "", fmt.Errorf("listener miss %s: %w", relPath, err)
		}
	case !errors.Is(err, store.ErrPageNotFound):
		return "", fmt.Errorf("listener miss %s: %w", relPath, err)
	}

	asked, _ := meta["asked"].([]any)
	entry := map[string]any{"date": day, "session": source, "question": question}
	if r := strings.TrimSpace(m.Reason); r != "" {
		entry["reason"] = r
	}
	if n := len(asked); n == 0 || !sameAsk(asked[n-1], entry) {
		asked = append(asked, entry)
	}

	title := question
	if t, ok := meta["title"].(string); ok && strings.TrimSpace(t) != "" {
		title = t
	} else if len([]rune(title)) > 80 {
		title = string([]rune(title)[:79]) + "…"
	}
	meta["title"] = title
	meta["tags"] = []any{"void", OriginListenerMiss}
	if emptyValue(meta["status"]) {
		meta["status"] = "unverified"
	}
	meta["origin"] = OriginListenerMiss
	// Kodama abstained, so whatever was meant to cover it did not.
	meta["lifecycle"] = "open"
	if emptyValue(meta["priority"]) {
		meta["priority"] = "low"
	}
	for _, key := range []string{"covers", "filled_by", "cues"} {
		if meta[key] == nil {
			meta[key] = []any{}
		}
	}
	meta["sources"] = appendMissing(meta["sources"], source)
	meta["asked"] = asked
	meta["updated"] = day

	body := listenerMissBody(m.ListenerName, question, asked)
	raw, err := ExportPage(meta, body)
	if err != nil {
		return "", err
	}
	_, exported, err := StorePage(ctx, pages, presenceID, relPath, raw, m.When)
	if err != nil {
		return "", fmt.Errorf("listener miss %s: %w", relPath, err)
	}
	if err := atomicWriteFile(filepath.Join(donorRoot, filepath.FromSlash(relPath)), []byte(exported)); err != nil {
		return "", fmt.Errorf("listener miss %s: %w", relPath, err)
	}
	logLine := fmt.Sprintf("## [%s] %s | %s | %s\n", day, "void", relPath, "listener asked; Kodama abstained")
	if err := appendFile(filepath.Join(donorRoot, filepath.FromSlash(LogMDRelPath(relPath))), logLine); err != nil {
		return "", fmt.Errorf("listener miss log: %w", err)
	}
	return relPath, nil
}

func listenerMissBody(listenerName, question string, asked []any) string {
	who := strings.TrimSpace(listenerName)
	if who == "" {
		who = "The listener"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", question)
	fmt.Fprintf(&b, "%s asked this and Kodama had nothing in the memorome to answer from, so it said so.", who)
	if n := len(asked); n > 1 {
		first, _ := asked[0].(map[string]any)
		fmt.Fprintf(&b, " Asked %d times, first on %s.", n, dayOf(first["date"]))
	}
	b.WriteString("\n\nThis void belongs to this listener's memory only. It is never shown to the donor or to another listener.\n")
	return b.String()
}

// sameAsk reports whether two asked: entries are one question in one session,
// as when a turn is retried.
func sameAsk(a any, b map[string]any) bool {
	prev, _ := a.(map[string]any)
	return fmt.Sprint(prev["session"]) == fmt.Sprint(b["session"]) && fmt.Sprint(prev["question"]) == fmt.Sprint(b["question"])
}

func appendMissing(list any, item string) []any {
	items, _ := list.([]any)
	for _, v := range items {
		if fmt.Sprint(v) == item {
			return items
		}
	}
	return append(items, item)
}

func appendFile(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(text)
	return err
}

// checkListenerMissOrigin keeps listener misses out of the donor tree: a page
// with origin listener_miss belongs in a listener's own voids/ folder (docs/14-memorome.md §5).
func checkListenerMissOrigin(relPath string, meta map[string]any) error {
	if origin, _ := meta["origin"].(string); origin != OriginListenerMiss {
		return nil
	}
	if id := store.ListenerOfPath(relPath); id != "" && strings.HasPrefix(relPath, store.ListenerCompiledPrefix(id)+"voids/") {
		return nil
	}
	return fmt.Errorf("origin: listener_miss is a listener's question, and it is filed only in that listener's own voids/ folder, which the engine writes when Kodama abstains. Do not write it at %s: use another origin, or leave the void out", relPath)
}
