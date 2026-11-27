// cspell:words wavs WAVS

package harness

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenimalabs/kodama/internal/audio"
	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/memorome"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/prompts"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

// TestLiveEngineLive runs the Gemini Live engine end to end against Vertex:
// Aina's starter memorome indexed in SQLite, Kodama's default friend prompt
// and working memory, the real memorome tools, and recorded questions
// streamed as 20 ms microphone frames in real time. The room is replaced by
// a sink that records what the listener app would receive. For each
// question it logs when the first clip of the answer would reach the app,
// counted from the end of the question, and what was heard and said.
//
//	KODAMA_LIVE_ENGINE=1 KODAMA_LIVE_WAVS=a.wav,b.wav \
//	go test ./internal/harness -run TestLiveEngineLive -v -count=1 -timeout 10m
//
// The WAVs are 16 kHz mono 16-bit (demo/out/*-e2e/wav). Uses Application
// Default Credentials on project kodama-500509 unless KODAMA_LIVE_PROJECT.
func TestLiveEngineLive(t *testing.T) {
	if os.Getenv("KODAMA_LIVE_ENGINE") == "" {
		t.Skip("KODAMA_LIVE_ENGINE not set")
	}
	wavs := strings.Split(os.Getenv("KODAMA_LIVE_WAVS"), ",")
	if len(wavs) == 0 || wavs[0] == "" {
		t.Skip("KODAMA_LIVE_WAVS not set")
	}
	project := os.Getenv("KODAMA_LIVE_PROJECT")
	if project == "" {
		project = "kodama-500509"
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Memorome root with Aina's starter pages and Kodama's default prompts.
	root := t.TempDir()
	const slug, donor = "donor-aina", "Aina Kaarnisto"
	copyTree(t, filepath.Join("..", "..", "..", "data", "memorome-starter", slug), filepath.Join(root, slug))
	if err := prompts.WriteFactory(root, slug, donor, prompts.WriteOptions{SkipSchemaIfExists: true}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KODAMA_MEMOROME_ROOT", root)
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	presences := data.NewPresenceRepo(db)
	presenceID, err := presences.Create(ctx, donor, slug)
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	if err := memorome.NewIndexer(root, pages, presences, nil).SweepPresence(ctx, presenceID, slug); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{}
	frames := make(chan []int16, 250)
	// Kodama's VAD marks the listener's turns (the default). Here its
	// timing on clean audio is reproduced: speech confirmed 80 ms in, and
	// the end after the 900 ms end-of-speech window.
	var activity chan bool
	if os.Getenv("KODAMA_LIVE_TURNS") != "live" {
		activity = make(chan bool, 4)
	}
	turns := &liveTurnLog{}
	prev := slog.Default()
	// Wrapping slog's default handler and setting the wrapper as the default
	// deadlocks (the default handler writes back through slog), so log to
	// stderr directly.
	slog.SetDefault(slog.New(turns.handler(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))))
	defer slog.SetDefault(prev)

	vs := NewVoiceSession("live-engine-0001", presenceID, "l1", "listener", VoiceSessionDeps{
		Handler:              &SessionHandler{cfg: cfg, memoromePages: pages, presences: presences},
		PresenceSlug:         slug,
		PromptVersion:        "1",
		ListenerName:         "Kaisa",
		ListenerRelationship: "daughter",
		Live: &LiveDeps{
			Model:     provider.GeminiLiveModel,
			Voice:     provider.GeminiLiveVoice(cfg),
			SilenceMs: provider.GeminiLiveSilenceMs(cfg),
			Frames:    frames,
			Activity:  activity,
			Dial:      VertexLiveDialer(project, provider.GeminiLiveLocation(cfg), provider.GeminiLiveModel),
		},
	})
	client := &timedClient{}
	vs.packetSink = client.sink
	vs.ttsQueue.Store(true)
	// The voice goes out on a track, as on dev, unless KODAMA_LIVE_AUDIO=clips.
	var track *fakeVoiceTrack
	if os.Getenv("KODAMA_LIVE_AUDIO") != "clips" {
		track = &fakeVoiceTrack{}
		vs.deps.Live.VoiceTrack = func() (LiveVoiceTrack, error) { return track, nil }
	}
	heardUntil := func() time.Time {
		if track != nil {
			_, last, _ := track.voicedAfter(time.Time{})
			return last.Add(liveTrackDelay)
		}
		return client.playedUntil()
	}
	done := make(chan error, 1)
	go func() { done <- vs.Run(ctx) }()

	silence := make([]int16, audio.FrameSamples16k)
	stream := func(pcm []int16) {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for off := 0; off < len(pcm); off += audio.FrameSamples16k {
			frames <- append([]int16(nil), pcm[off:min(off+audio.FrameSamples16k, len(pcm))]...)
			<-tick.C
		}
	}
	// waitAnswer keeps the mic open (silence) until Live has finished the
	// answer (Kodama's transcript arrives) and the app would have finished
	// playing it, as a listener waits before asking the next question.
	waitAnswer := func(agentsBefore int, max time.Duration) {
		deadline := time.Now().Add(max)
		for time.Now().Before(deadline) && client.agentCount() <= agentsBefore {
			stream(silence)
		}
		for time.Now().Before(deadline) && time.Now().Before(heardUntil().Add(time.Second)) {
			stream(silence)
		}
	}
	waitAnswer(0, 30*time.Second)
	t.Logf("greeting: %q", client.lastAgent())

	for _, path := range wavs {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		pcm, rate, err := audio.ParseWAV(raw)
		if err != nil || rate != 16000 {
			t.Fatalf("%s: rate %d, err %v", path, rate, err)
		}
		clipsBefore, agentsBefore := client.clipCount(), client.agentCount()
		if activity != nil {
			stream(pcm[:min(len(pcm), 4*audio.FrameSamples16k)])
			activity <- true
			stream(pcm[min(len(pcm), 4*audio.FrameSamples16k):])
		} else {
			stream(pcm)
		}
		end := time.Now()
		if activity != nil {
			for range 45 {
				stream(silence)
			}
			activity <- false
		}
		waitAnswer(agentsBefore, 45*time.Second)
		if track != nil {
			first, last, gaps := track.voicedAfter(end)
			ms := int64(-1)
			if !first.IsZero() {
				// When the listener would hear it: the frame plus the way to them.
				ms = first.Add(liveTrackDelay).Sub(end).Milliseconds()
			}
			t.Logf("%s: voice heard %d ms after the question, %.1f s of it, gaps %v; heard %q; said %q; %s",
				filepath.Base(path), ms, last.Sub(first).Seconds(), gaps, client.lastUser(), client.lastAgent(), turns.last())
			continue
		}
		first := client.firstClipAfter(clipsBefore)
		ms := int64(-1)
		if !first.IsZero() {
			ms = first.Sub(end).Milliseconds()
		}
		t.Logf("%s: first clip at the app %d ms after the question; heard %q; said %q; %s",
			filepath.Base(path), ms, client.lastUser(), client.lastAgent(), turns.last())
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, body, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// timedClient records when each tts.audio clip completed and the last
// transcripts, as the listener app would see them.
type timedClient struct {
	mu        sync.Mutex
	buf       []byte
	clips     []time.Time
	user, bot string
	agents    int
	// played is when the app would finish playing every clip so far: clips
	// play one after another, each from when it arrived or the last ended.
	played time.Time
}

func (c *timedClient) sink(pck lksdk.DataPacket) error {
	udp, ok := pck.(*lksdk.UserDataPacket)
	if !ok {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if udp.Topic == "tts.audio" {
		if binary.BigEndian.Uint32(udp.Payload[0:4]) == 0 {
			c.buf = nil
		}
		c.buf = append(c.buf, udp.Payload[8:]...)
		if uint32(len(c.buf)) == binary.BigEndian.Uint32(udp.Payload[4:8]) {
			now := time.Now()
			c.clips = append(c.clips, now)
			start := now
			if c.played.After(now) {
				start = c.played
			}
			c.played = start.Add(time.Duration(float64(len(c.buf)-44) / (liveOutRate * 2) * float64(time.Second)))
			c.buf = nil
		}
		return nil
	}
	var ev map[string]any
	if json.Unmarshal(udp.Payload, &ev) == nil && ev["type"] == "transcript" {
		text, _ := ev["text"].(string)
		switch ev["role"] {
		case "user":
			c.user = text
		case "agent":
			c.bot = text
			c.agents++
		}
	}
	return nil
}

func (c *timedClient) clipCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.clips)
}

func (c *timedClient) firstClipAfter(n int) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.clips) > n {
		return c.clips[n]
	}
	return time.Time{}
}

func (c *timedClient) agentCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.agents
}

func (c *timedClient) playedUntil() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.played
}

func (c *timedClient) lastUser() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.user
}

func (c *timedClient) lastAgent() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bot
}

// liveTurnLog keeps the last live.turn log record.
type liveTurnLog struct {
	mu   sync.Mutex
	line string
}

func (l *liveTurnLog) last() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.line
}

func (l *liveTurnLog) handler(next slog.Handler) slog.Handler {
	return &turnLogHandler{log: l, next: next}
}

type turnLogHandler struct {
	log  *liveTurnLog
	next slog.Handler
}

func (h *turnLogHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return h.next.Enabled(ctx, lvl)
}

func (h *turnLogHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == "live.turn" {
		var b strings.Builder
		r.Attrs(func(a slog.Attr) bool {
			switch a.Key {
			case "first_audio_ms", "measured_from", "tools", "interrupted":
				b.WriteString(a.Key + "=" + a.Value.String() + " ")
			}
			return true
		})
		h.log.mu.Lock()
		h.log.line = strings.TrimSpace(b.String())
		h.log.mu.Unlock()
	}
	return h.next.Handle(ctx, r)
}

func (h *turnLogHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return &turnLogHandler{log: h.log, next: h.next.WithAttrs(as)}
}

func (h *turnLogHandler) WithGroup(name string) slog.Handler {
	return &turnLogHandler{log: h.log, next: h.next.WithGroup(name)}
}
