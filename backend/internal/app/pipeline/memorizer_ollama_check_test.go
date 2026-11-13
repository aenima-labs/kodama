//go:build sqlite_fts5 && ollamacheck

package pipeline

// A manual check, not part of CI: it runs the memorizer on a local Ollama
// and counts the page writes that reach Kodama against the write calls
// Ollama's gemma4 parser could not read and dropped. It needs Ollama on
// the host with gemma4:e4b, and it reads Ollama's server log to see the
// dropped calls, because Kodama never sees them.
//
//	go test -tags 'sqlite_fts5 ollamacheck' -run TestMemorizerOllamaWrites -v -timeout 60m ./internal/app/pipeline/
//
// Settings (environment):
//
//	KODAMA_CHECK_PASSES   memorizer passes to run (default 8)
//	KODAMA_CHECK_OLLAMA   Ollama base URL (default http://127.0.0.1:11434)
//	KODAMA_CHECK_MODEL    model tag (default gemma4:e4b)
//	KODAMA_CHECK_THINK    ollama.think: "off" (default, as the recall eval stack), "on" or "" (Ollama decides)
//	KODAMA_CHECK_LOG      Ollama's server log (default /opt/homebrew/var/log/ollama.log)
//	KODAMA_CHECK_TEMPERATURE  ollama.memorizer_temperature (default 0.2, as config/base.yaml; 0 sends none)
//	KODAMA_CHECK_TRACE    a file for every tool call that reached Kodama, as JSON lines (default none)
//
// Each call of a page tool (memorome_write_fields, memorome_write,
// memorome_append) either reaches Kodama, where it is done or refused (the
// model sees that error), or is dropped by Ollama (nobody sees it).
//
// cspell:words suminagashi Hayato Mori
//
// The donor is the synthetic persona of data/memorome-starter/donor-tessaly,
// with the factory SCHEMA.md a presence gets; the four listener sessions
// below talk about pages in that memorome.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ollama/ollama/api"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness"
	"github.com/aenimalabs/kodama/internal/memorome"
)

type checkSession struct {
	listenerID string
	turns      [][2]string // role, text
}

var checkSessions = []checkSession{
	{"eval-4b7d0c2e91a35f6d8e10", [][2]string{
		{"listener", "I still have one of her fisherman's jumpers."},
		{"agent", "She knitted one each winter, always in undyed wool, and never made two alike."},
		{"listener", "By the way, which university did mom study at?"},
		{"agent", "It seems Tessaly never mentioned studying at a university. She did travel to Japan once, though, to learn suminagashi, which was this art of floating-ink marbling."},
	}},
	{"eval-9a2f61c03d7e48b5a1c4", [][2]string{
		{"listener", "Grandma told me she got a prize for her honey once. Do you remember that?"},
		{"agent", "Her heather honey won second prize at the Dunmere fair in 1991. She always said the winner had added sugar."},
		{"listener", "That sounds like her. Did she keep the bees herself?"},
		{"agent", "I do not have anything on who looked after the hives. She never said."},
	}},
	{"eval-c71e0b5d24a9f3e8b6d2", [][2]string{
		{"listener", "My cousin says Mum went to Japan for a whole year. Is that right?"},
		{"agent", "In 1998 she travelled to Japan for three weeks, not a year, to study suminagashi with a teacher named Hayato Mori."},
		{"listener", "Three weeks. Did she ever go back?"},
		{"agent", "She never mentioned going back. She called it the only time she felt like a beginner again."},
	}},
	{"eval-e05a8f3b17c26d94a0b8", [][2]string{
		{"listener", "I found a green fountain pen in her desk. Was it special?"},
		{"agent", "At nine she won a prize for penmanship: a green fountain pen she kept all her life."},
		{"listener", "Which school was that?"},
		{"agent", "She never told me the name of the school. I only know she disliked arithmetic and was punished once for drawing in the margins."},
	}},
}

// countingHandler counts the adapter's warnings about output Ollama
// dropped, and the memorizer's about frontmatter that got no body.
type countingHandler struct {
	slog.Handler
	retried, gaveUp, noBody *atomic.Int64
}

func (h countingHandler) Handle(ctx context.Context, r slog.Record) error {
	switch {
	case strings.Contains(r.Message, "dropped by Ollama's parser; asking again"):
		h.retried.Add(1)
	case strings.Contains(r.Message, "dropped again"):
		h.gaveUp.Add(1)
	case strings.Contains(r.Message, "got no body was dropped"):
		h.noBody.Add(1)
	}
	return h.Handler.Handle(ctx, r)
}

func (h countingHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return countingHandler{h.Handler.WithAttrs(as), h.retried, h.gaveUp, h.noBody}
}

func (h countingHandler) WithGroup(name string) slog.Handler {
	return countingHandler{h.Handler.WithGroup(name), h.retried, h.gaveUp, h.noBody}
}

var droppedCallRe = regexp.MustCompile(`msg="gemma4 tool call[^"]*".*content="?call:([a-z_]+)`)

// droppedCalls returns the names of the tool calls Ollama logged as
// unreadable after byte offset start of its log.
func droppedCalls(t *testing.T, logPath string, start int64) []string {
	t.Helper()
	f, err := os.Open(logPath)
	if err != nil {
		t.Fatalf("open Ollama log: %v", err)
	}
	defer f.Close()
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		t.Fatalf("seek Ollama log: %v", err)
	}
	var names []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if m := droppedCallRe.FindStringSubmatch(sc.Text()); m != nil {
			names = append(names, m[1])
		}
	}
	return names
}

func logSize(t *testing.T, path string) int64 {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat Ollama log: %v", err)
	}
	return st.Size()
}

// chatRecorder sits between Kodama and Ollama and records the tool calls
// that reach Kodama, so a pass can show what the model wrote.
type chatRecorder struct {
	target string
	mu     sync.Mutex
	calls  []api.ToolCall
	// toolErrors are the tool results sent back to the model that carry an
	// error, each once.
	toolErrors []string
	seen       map[string]bool
}

func (r *chatRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	var chatReq api.ChatRequest
	if req.URL.Path == "/api/chat" && json.Unmarshal(body, &chatReq) == nil {
		r.mu.Lock()
		if r.seen == nil {
			r.seen = map[string]bool{}
		}
		for _, m := range chatReq.Messages {
			key := m.ToolCallID + "\x00" + m.Content
			if m.Role == "tool" && strings.Contains(m.Content, `"error"`) && !r.seen[key] {
				r.seen[key] = true
				r.toolErrors = append(r.toolErrors, m.ToolName+": "+m.Content)
			}
		}
		r.mu.Unlock()
	}
	out, err := http.NewRequestWithContext(req.Context(), req.Method, r.target+req.URL.RequestURI(), bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	out.Header = req.Header.Clone()
	resp, err := http.DefaultClient.Do(out)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	flusher, _ := w.(http.Flusher)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := sc.Bytes()
		_, _ = w.Write(append(append([]byte{}, line...), '\n'))
		if flusher != nil {
			flusher.Flush()
		}
		var chunk api.ChatResponse
		if req.URL.Path == "/api/chat" && json.Unmarshal(line, &chunk) == nil && len(chunk.Message.ToolCalls) > 0 {
			r.mu.Lock()
			r.calls = append(r.calls, chunk.Message.ToolCalls...)
			r.mu.Unlock()
		}
	}
}

// take returns the calls and tool errors recorded since the last take.
func (r *chatRecorder) take() ([]api.ToolCall, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls, errs := r.calls, r.toolErrors
	r.calls, r.toolErrors, r.seen = nil, nil, nil
	return calls, errs
}

// pageOf is the page text of a write call, in the shapes tried: one
// "content" string, a "lines" list, or (fields and) "markdown".
func pageOf(args map[string]any) string {
	if s, ok := args["content"].(string); ok {
		return s
	}
	if lines, ok := args["lines"].([]any); ok {
		parts := make([]string, 0, len(lines))
		for _, l := range lines {
			s, _ := l.(string)
			parts = append(parts, s)
		}
		return strings.Join(parts, "\n")
	}
	markdown, _ := args["markdown"].(string)
	if fields, ok := args["fields"].(string); ok {
		return "---\n" + normalizeFields(fields) + "\n---\n\n" + markdown
	}
	return markdown
}

func envOr(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

// seedCheckPass creates the donor, a listener session with turns, and the
// donor's starter memorome (files under root/slug and rows in the page
// store, so memorome_search and memorome_read find them).
func seedCheckPass(t *testing.T, db *data.DB, root, starter, slug, sessionID string, s checkSession) {
	t.Helper()
	ctx := context.Background()
	const presenceID = "22222222-2222-2222-2222-222222222222"
	const donorID = "00000000-0000-0000-0000-000000000002"
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, display_name) VALUES (?, 'system')`, []any{donorID}},
		{`INSERT INTO donors (id, user_id) VALUES (?, ?)`, []any{donorID, donorID}},
		{`INSERT INTO presences (id, donor_id, display_name, slug) VALUES (?, ?, 'Tessaly Brackwen', ?)`, []any{presenceID, donorID, slug}},
		{`INSERT INTO sessions (id, presence_id, listener_id) VALUES (?, ?, ?)`, []any{sessionID, presenceID, s.listenerID}},
	} {
		if _, err := db.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	at := time.Now().Add(-10 * time.Minute)
	for i, turn := range s.turns {
		if _, err := db.Exec(ctx,
			`INSERT INTO conversations (id, session_id, presence_id, listener_id, mode, role, turn_id, content_text, created_at) VALUES (?, ?, ?, ?, 'interaction', ?, ?, ?, ?)`,
			fmt.Sprintf("%s-%d", sessionID, i), sessionID, presenceID, s.listenerID, turn[0], fmt.Sprintf("%s-t%d", sessionID, i/2), turn[1], at.Add(time.Duration(i)*9*time.Second).Unix(),
		); err != nil {
			t.Fatalf("seed turn: %v", err)
		}
	}
	pages := data.NewMemoromePageRepo(db)
	dst := filepath.Join(root, slug)
	err := filepath.WalkDir(starter, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(starter, path)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dst, rel)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dst, rel), raw, 0o644); err != nil {
			return err
		}
		if strings.HasPrefix(rel, "compiled/") && strings.HasSuffix(rel, ".md") {
			if _, _, err := memorome.StorePage(ctx, pages, presenceID, filepath.ToSlash(rel), string(raw), at); err != nil {
				return fmt.Errorf("store %s: %w", rel, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed memorome: %v", err)
	}
	// The starter's SCHEMA.md is a stub that says the fixture is never
	// written. A presence gets the factory schema, which asks for YAML
	// frontmatter on every page; the eval presences of the 11-11 recall
	// runs had it too.
	schema, err := harness.DefaultSchemaMD("Tessaly Brackwen")
	if err != nil {
		t.Fatalf("factory schema: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dst, "SCHEMA.md"), []byte(schema), 0o644); err != nil {
		t.Fatalf("write SCHEMA.md: %v", err)
	}
}

func TestMemorizerOllamaWrites(t *testing.T) {
	passes, err := strconv.Atoi(envOr("KODAMA_CHECK_PASSES", "8"))
	if err != nil {
		t.Fatalf("KODAMA_CHECK_PASSES: %v", err)
	}
	logPath := envOr("KODAMA_CHECK_LOG", "/opt/homebrew/var/log/ollama.log")
	starter, err := filepath.Abs("../../../../data/memorome-starter/donor-tessaly")
	if err != nil {
		t.Fatal(err)
	}
	rec := &chatRecorder{target: envOr("KODAMA_CHECK_OLLAMA", "http://127.0.0.1:11434")}
	proxy := httptest.NewServer(rec)
	t.Cleanup(proxy.Close)
	cfg := &config.Config{}
	cfg.Ollama.BaseURL = proxy.URL
	cfg.Ollama.Model = envOr("KODAMA_CHECK_MODEL", "gemma4:e4b")
	cfg.Ollama.Think = envOr("KODAMA_CHECK_THINK", "off")
	cfg.Ollama.TimeoutMS = 300000
	cfg.Models.LLMProvider = "ollama-local"
	temp, err := strconv.ParseFloat(envOr("KODAMA_CHECK_TEMPERATURE", "0.2"), 64)
	if err != nil {
		t.Fatalf("KODAMA_CHECK_TEMPERATURE: %v", err)
	}
	cfg.Ollama.MemorizerTemperature = temp
	t.Logf("model %s, think %q, memorizer temperature %v (0: none sent)", cfg.Ollama.Model, cfg.Ollama.Think, cfg.Ollama.MemorizerTemperature)

	var retried, gaveUp, noBody atomic.Int64
	prev := slog.Default()
	slog.SetDefault(slog.New(countingHandler{slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}), &retried, &gaveUp, &noBody}))
	t.Cleanup(func() { slog.SetDefault(prev) })

	// KODAMA_CHECK_TRACE, when set, is a file that gets every tool call
	// that reached Kodama, one JSON object per line.
	var trace *json.Encoder
	if path := os.Getenv("KODAMA_CHECK_TRACE"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			t.Fatalf("trace: %v", err)
		}
		t.Cleanup(func() { f.Close() })
		trace = json.NewEncoder(f)
	}

	// Every call of a page tool the model made either reached Kodama or
	// was dropped by Ollama (nobody sees that). One that reached Kodama
	// was done, or refused by the tool (the model sees that error). A page
	// is stored by a body write (memorome_write, memorome_append) and, at
	// the end of a pass, by frontmatter given for a page that exists;
	// frontmatter for a page that never got a body is dropped then.
	pageTool := map[string]bool{"memorome_write_fields": true, "memorome_write": true, "memorome_append": true}
	reached, droppedBy, refusedBy := map[string]int{}, map[string]int{}, map[string]int{}
	var stored, emptyPasses int
	for i := 0; i < passes; i++ {
		s := checkSessions[i%len(checkSessions)]
		db := newTestDB(t)
		root := t.TempDir()
		sessionID := fmt.Sprintf("check-%02d-%d", i, time.Now().Unix())
		seedCheckPass(t, db, root, starter, "donor-tessaly", sessionID, s)

		start := logSize(t, logPath)
		began := time.Now()
		r0, g0, n0 := retried.Load(), gaveUp.Load(), noBody.Load()
		ingestErr := memorizerIngest(context.Background(), sessionID, cfg, root,
			data.NewConversationRepo(db), data.NewMemoromePageRepo(db),
			data.NewMemoromeLogRepo(db), data.NewPresenceRepo(db), nil, publishOnlyJS{})
		time.Sleep(500 * time.Millisecond) // let Ollama flush its log

		var ok int
		if err := db.QueryRow(context.Background(),
			`SELECT COUNT(*) FROM memorome_log WHERE session_id = ? AND summary LIKE 'memorizer %'`, sessionID,
		).Scan(&ok); err != nil {
			t.Fatalf("count writes: %v", err)
		}
		passCalls, passDropped, passRefused := map[string]int{}, map[string]int{}, map[string]int{}
		for _, name := range droppedCalls(t, logPath, start) {
			if pageTool[name] {
				passDropped[name]++
			}
		}
		calls, toolErrors := rec.take()
		for _, c := range calls {
			if pageTool[c.Function.Name] {
				passCalls[c.Function.Name]++
			}
		}
		for _, e := range toolErrors {
			name, _, _ := strings.Cut(e, ":")
			if pageTool[name] {
				passRefused[name]++
			}
		}
		var made, lost, refused int
		for name := range pageTool {
			reached[name] += passCalls[name]
			droppedBy[name] += passDropped[name]
			refusedBy[name] += passRefused[name]
			made += passCalls[name] + passDropped[name]
			lost += passDropped[name]
			refused += passRefused[name]
		}
		stored += ok
		if ok == 0 {
			emptyPasses++
		}
		t.Logf("pass %d (%s): page calls %d (fields %d, write %d, append %d): dropped by Ollama %d, refused by the tool %d; pages stored %d, frontmatter without a body %d; adapter retries %d (gave up %d), %s, err=%v",
			i, s.listenerID, made,
			passCalls["memorome_write_fields"]+passDropped["memorome_write_fields"],
			passCalls["memorome_write"]+passDropped["memorome_write"],
			passCalls["memorome_append"]+passDropped["memorome_append"],
			lost, refused, ok, noBody.Load()-n0, retried.Load()-r0, gaveUp.Load()-g0, time.Since(began).Round(time.Second), ingestErr)
		if trace != nil {
			for _, c := range calls {
				_ = trace.Encode(map[string]any{"pass": i, "name": c.Function.Name, "args": c.Function.Arguments.ToMap()})
			}
		}
		for _, e := range toolErrors {
			t.Logf("    tool error %.300s", e)
		}
		for _, c := range calls {
			args := c.Function.Arguments.ToMap()
			switch c.Function.Name {
			case "memorome_write", "memorome_append":
				page := pageOf(args)
				first, _, _ := strings.Cut(page, "\n")
				t.Logf("    call %s %v: %d bytes, first line %q", c.Function.Name, args["path"], len(page), first)
			case "memorome_write_fields":
				fields, _ := args["fields"].(string)
				first, _, _ := strings.Cut(fields, "\n")
				t.Logf("    call %s %v: %d bytes, first line %q", c.Function.Name, args["path"], len(fields), first)
			default:
				t.Logf("    call %s %v", c.Function.Name, args)
			}
		}
	}
	var made, lost, refused int
	for name := range pageTool {
		made += reached[name] + droppedBy[name]
		lost += droppedBy[name]
		refused += refusedBy[name]
	}
	pct := func(n int) float64 {
		if made == 0 {
			return 0
		}
		return 100 * float64(n) / float64(made)
	}
	t.Logf("TOTAL %d passes: page calls %d: dropped by Ollama %d (%.0f%%), refused by the tool %d (%.0f%%); pages stored %d; frontmatter without a body %d; passes that stored nothing %d; adapter retries %d (gave up %d)",
		passes, made, lost, pct(lost), refused, pct(refused), stored, noBody.Load(), emptyPasses, retried.Load(), gaveUp.Load())
	for _, name := range []string{"memorome_write_fields", "memorome_write", "memorome_append"} {
		t.Logf("    %s: calls %d, dropped by Ollama %d, refused %d", name, reached[name]+droppedBy[name], droppedBy[name], refusedBy[name])
	}
}
