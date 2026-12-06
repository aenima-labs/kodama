package harness

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/genai"

	"github.com/aenimalabs/kodama/internal/data"
	promptctx "github.com/aenimalabs/kodama/internal/harness/context"
	"github.com/aenimalabs/kodama/internal/harness/tools"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/telemetry"
	"github.com/aenimalabs/kodama/internal/usage"
)

// The Gemini Live engine runs a listener voice session as one Vertex Live
// session: Live hears the listener's microphone, decides when the turn ends,
// calls Kodama's memorome tools and speaks. It replaces the cascade's VAD,
// STT, gates, ADK runner, fillers and TTS for that session. The session keeps
// Kodama's system prompt, working memory, memorome tools, turn records and
// data-channel events, so the listener app and the e2e harness see the same
// protocol. A presence selects it with realtime provider gemini-live.
//
// Not carried over from the cascade (first version): the speech gate (Live
// answers whatever it hears), the output gates and token-level provenance
// (no cite or abstain tool; reads are recorded), fillers, the tour, photos,
// per-turn working memory (it is rendered once, at connect), cloned voices,
// and conversation embeddings of each turn.

// LiveDeps selects the Live engine for a voice session.
type LiveDeps struct {
	Model     string
	Voice     string
	SilenceMs int
	// Frames is every 16 kHz 20 ms microphone frame, silence included.
	Frames <-chan []int16
	// Activity, when set, is Kodama's VAD marking the listener's speech
	// (true at the start of a segment, false at its end). Live's own
	// activity detection is then off and the engine opens and closes each
	// listener turn for Live. Without it, Live detects speech itself.
	Activity <-chan bool
	// Dial opens a Live connection with cfg.
	Dial LiveDialer
	// VoiceTrack, when set, publishes the agent's voice track in the room,
	// which then carries Live's audio instead of tts.audio clips. The
	// engine falls back to clips when it fails.
	VoiceTrack func() (VoiceTrack, error)
	// ExtendMute moves the end of the VAD mute that AudioMuteFor started
	// without resetting its barge-in count. Used with VoiceTrack.
	ExtendMute func(time.Duration)
}

// LiveDialer opens one Live connection.
type LiveDialer func(ctx context.Context, cfg *genai.LiveConnectConfig) (LiveConn, error)

// LiveConn is the part of a genai Live session the engine uses. Sends may
// come from several goroutines; implementations serialise them.
type LiveConn interface {
	SendRealtime(genai.LiveRealtimeInput) error
	SendClientContent(genai.LiveClientContentInput) error
	SendToolResponse(genai.LiveToolResponseInput) error
	Receive() (*genai.LiveServerMessage, error)
	Close() error
}

// VertexLiveDialer connects to model on Vertex with Application Default
// Credentials.
func VertexLiveDialer(project, location, model string) LiveDialer {
	return func(ctx context.Context, cfg *genai.LiveConnectConfig) (LiveConn, error) {
		client, err := genai.NewClient(ctx, &genai.ClientConfig{Backend: genai.BackendVertexAI, Project: project, Location: location})
		if err != nil {
			return nil, fmt.Errorf("gemini live client: %w", err)
		}
		sess, err := client.Live.Connect(ctx, model, cfg)
		if err != nil {
			return nil, fmt.Errorf("gemini live connect %s/%s: %w", location, model, err)
		}
		return &genaiLiveConn{sess: sess}, nil
	}
}

type genaiLiveConn struct {
	mu   sync.Mutex
	sess *genai.Session
}

func (c *genaiLiveConn) SendRealtime(in genai.LiveRealtimeInput) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sess.SendRealtimeInput(in)
}

func (c *genaiLiveConn) SendClientContent(in genai.LiveClientContentInput) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sess.SendClientContent(in)
}

func (c *genaiLiveConn) SendToolResponse(in genai.LiveToolResponseInput) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sess.SendToolResponse(in)
}

func (c *genaiLiveConn) Receive() (*genai.LiveServerMessage, error) { return c.sess.Receive() }
func (c *genaiLiveConn) Close() error                               { return c.sess.Close() }

const (
	liveInMIME  = "audio/pcm;rate=16000"
	liveOutRate = 24000
	// Context compression keeps a long session going (audio sessions stop
	// at 15 minutes without it) and caps what each turn re-bills.
	liveCompressTrigger = 24000
	liveCompressTarget  = 16000
	liveMaxReconnects   = 5
	// livePrerollFrames is the audio kept from before Kodama's VAD confirms
	// speech, sent after activity start so Live hears the first syllable.
	livePrerollFrames = 15 // 300 ms
)

// liveSessionNote replaces what the friend prompt says about tools the Live
// engine does not have.
func liveSessionNote(declared []*genai.FunctionDeclaration) string {
	const intro = `

# This session

You hear the listener's voice and answer in speech. The working-memory block is below, at the end of these instructions, instead of in each turn. `
	if len(declared) == 0 {
		return intro + "You have no tools in this session: you cannot search or read memories, and there is no cite or abstain tool. Ground what you say in the working-memory block, and when it does not hold the answer, say so plainly."
	}
	names := make([]string, len(declared))
	for i, d := range declared {
		names[i] = d.Name
	}
	note := intro + "Your tools are " + strings.Join(names, " and ") + ". There is no cite or abstain tool in this session: ground what you say in what you read, and when the memories do not hold the answer, say so plainly."
	if slices.Contains(names, "memorome_read") {
		note += " When a search returns a void page (under voids/) that matches the question, read it before you answer and follow what it says."
	}
	return note
}

// liveVoidNote goes on each void page in Live's search results. On 1 Dec 2026
// Live declined starter1 from the void's search excerpt without reading the
// page, so the decline cited nothing; a page Live reads is cited.
const liveVoidNote = "A void page: a topic the donor declined or never covered. If it matches the question, read it with memorome_read before you answer, and follow what it says."

// liveSearchHit is a memorome_search result as Live sees it.
type liveSearchHit struct {
	tools.MemoromeSearchResult
	Note string `json:"note,omitempty"`
}

// liveSearchResult adds liveVoidNote to the void pages in a search result.
func liveSearchResult(found tools.MemoromeSearchOutput) any {
	hits := make([]liveSearchHit, 0, len(found.Results))
	for _, r := range found.Results {
		h := liveSearchHit{MemoromeSearchResult: r}
		if data.IsVoidPath(r.Path) {
			h.Note = liveVoidNote
		}
		hits = append(hits, h)
	}
	return struct {
		Results []liveSearchHit `json:"results"`
	}{hits}
}

// assembleLiveTurn is assembleTurn for the Live engine. Live declares its
// own tools (liveToolDeclarations), so the role file must not name an opt-in
// tool of the cascade agent.
func assembleLiveTurn(turn promptctx.Turn) (assembled, error) {
	turn.Recall.Neighbors = false
	return assembleTurn(turn)
}

// runLive is Run for a session on the Live engine.
func (vs *VoiceSession) runLive(ctx context.Context) error {
	live := vs.deps.Live
	if live.Dial == nil {
		return errLiveNotConfigured
	}
	ctx = vs.startAccounting(ctx)
	go vs.heartbeat(ctx)
	vs.sessionStart = time.Now()
	ctx, sessionSpan := telemetry.Tracer().Start(ctx, "kodama.session", trace.WithAttributes(
		attribute.String("kodama.operation", "session"),
		attribute.String("kodama.engine", provider.ProviderGeminiLive),
		attribute.String("session.id", vs.sessionID),
		attribute.String("role", vs.role),
		attribute.String("presence", vs.presenceID),
	))
	vs.sessionSpanID = sessionSpan.SpanContext().SpanID().String()
	vs.mu.Lock()
	vs.sessionCtx = ctx
	vs.mu.Unlock()
	defer func() {
		sessionSpan.End()
		telemetry.Drop(sessionSpan.SpanContext().TraceID().String())
	}()
	defer vs.closeSession()
	if err := vs.loadSystemPrompt(); err != nil {
		return err
	}
	if vs.deps.Handler != nil {
		name, err := vs.deps.Handler.PresenceDisplayName(ctx, vs.presenceID)
		if err != nil {
			slog.Warn("live: presence display name", "session", vs.sessionID, "err", err)
		}
		vs.donorName = name
	}
	vs.publishAgentState("listening")

	mat, err := vs.collectTurn(ctx, promptctx.KindSpeakFirst, "")
	if err != nil {
		return fmt.Errorf("live: working memory: %w", err)
	}
	asm, err := assembleLiveTurn(mat.Turn())
	if err != nil {
		return fmt.Errorf("live: system instruction: %w", err)
	}
	greeting, err := promptctx.RenderUser(mat.Turn())
	if err != nil {
		return fmt.Errorf("live: greeting: %w", err)
	}
	withheld := mat.Turn().WithholdTools
	if len(withheld) > 0 {
		// Live recalls nothing per turn, so without the lookup tools the
		// session has only what the working memory held at connect.
		slog.Warn("live: the presence withholds the memorome lookup tools, and the Live engine runs no recall placement; replies can ground only in the working memory",
			"session", vs.sessionID, "recall", vs.recall.currentSettings().EffectiveMode())
	}
	ls := &liveSession{
		vs:       vs,
		deps:     live,
		cfg:      vs.liveConnectConfig(asm, withheld),
		withheld: withheld,
		pending:  map[string]bool{},
	}
	ls.speaker = newLiveSpeaker(vs)
	if live.Activity != nil {
		ls.speaker.muteFor = vs.deps.AudioMuteFor
		ls.speaker.extendMute = live.ExtendMute
	}
	if live.VoiceTrack != nil {
		if track, err := startVoiceTrack(ctx, vs.sessionID, live.VoiceTrack); err != nil {
			slog.Warn("live: no voice track, sending clips", "session", vs.sessionID, "err", err)
		} else {
			ls.speaker.track = track
			defer track.close()
		}
	}
	go ls.speaker.run(ctx)
	if err := ls.connect(ctx); err != nil {
		vs.publishAgentError("Kodama could not start the conversation")
		return err
	}
	defer ls.close()
	slog.Info("live: session started", "session", vs.sessionID, "model", live.Model, "voice", live.Voice)
	// The API's join and session document wait for the session to be marked
	// ready. Typed turns over HTTP run the cascade's text path, which a Live
	// session does not have.
	unsub, err := vs.enableTurnSubject(func(msg *nats.Msg) {
		_ = msg.Respond([]byte(`{"error":"typed turns are not supported on the Gemini Live engine"}`))
	})
	if err != nil {
		slog.Error("live: mark session ready", "session", vs.sessionID, "err", err)
	} else {
		defer unsub()
	}

	if vs.shouldSpeakFirst(ctx) {
		vs.awaitListenerMic(ctx)
		ls.sendText(greeting)
	}
	vs.publishSessionReady()

	reconnects := 0
	inActivity := false
	var preroll [][]int16
	for {
		select {
		case <-ctx.Done():
			vs.maybePublishMaintainJob(context.Background())
			return nil

		case frame, ok := <-live.Frames:
			if !ok {
				vs.maybePublishMaintainJob(context.Background())
				return nil
			}
			if vs.IsPaused() {
				continue
			}
			if live.Activity != nil && !inActivity {
				preroll = append(preroll, frame)
				if len(preroll) > livePrerollFrames {
					preroll = preroll[1:]
				}
				continue
			}
			ls.sendAudio(frame)

		case start, ok := <-live.Activity:
			if !ok || start == inActivity || vs.IsPaused() {
				continue
			}
			inActivity = start
			ls.activity(start, preroll)
			preroll = nil

		case <-vs.deps.BargeInCh:
			// Kodama's VAD heard the listener talk over playback.
			if ls.speaker.playing(time.Now()) {
				ls.cut()
			}

		case pause, ok := <-vs.deps.ControlCh:
			if ok {
				vs.SetPaused(pause)
				if !pause {
					vs.publishAgentState("listening")
				}
			}

		case device, ok := <-vs.deps.DeviceCh:
			if ok && vs.ttsQueue.Swap(device.TTSQueue) != device.TTSQueue {
				slog.Info("client tts queue", "session", vs.sessionID, "queue", device.TTSQueue)
			}

		case text, ok := <-vs.deps.TextCh:
			if !ok {
				vs.maybePublishMaintainJob(context.Background())
				return nil
			}
			if text = strings.TrimSpace(text); text != "" && !vs.IsPaused() {
				ls.sendText(text)
			}

		case err := <-ls.ended:
			if ctx.Err() != nil {
				continue
			}
			if reconnects >= liveMaxReconnects || ls.resumeHandle() == "" {
				vs.publishAgentError("Kodama lost the conversation")
				return fmt.Errorf("live: session ended: %w", err)
			}
			reconnects++
			slog.Info("live: reconnecting with the resumption handle", "session", vs.sessionID, "attempt", reconnects, "after", err)
			if cerr := ls.connect(ctx); cerr != nil {
				vs.publishAgentError("Kodama lost the conversation")
				return cerr
			}
		}
	}
}

// liveConnectConfig is the Live session setup: Kodama's filled role file,
// the working-memory document, the memorome tools the presence does not
// withhold, transcription both ways, Live's own end-of-speech detection,
// compression and resumption.
func (vs *VoiceSession) liveConnectConfig(asm assembled, withheld []string) *genai.LiveConnectConfig {
	live := vs.deps.Live
	declared := liveToolDeclarations(withheld)
	var offered []*genai.Tool
	if len(declared) > 0 {
		offered = []*genai.Tool{{FunctionDeclarations: declared}}
	}
	system := asm.system + liveSessionNote(declared)
	if asm.wm != "" {
		system += "\n\n" + asm.wm
	}
	vocab := liveVocabulary(vs.donorName, vs.deps.ListenerName, memoromeEntityTitles(vs.deps.PresenceSlug))
	return &genai.LiveConnectConfig{
		ResponseModalities: []genai.Modality{genai.ModalityAudio},
		SpeechConfig: &genai.SpeechConfig{VoiceConfig: &genai.VoiceConfig{
			PrebuiltVoiceConfig: &genai.PrebuiltVoiceConfig{VoiceName: live.Voice},
		}},
		SystemInstruction:        genai.NewContentFromText(system, genai.RoleUser),
		Tools:                    offered,
		InputAudioTranscription:  &genai.AudioTranscriptionConfig{CustomVocabulary: vocab},
		OutputAudioTranscription: &genai.AudioTranscriptionConfig{},
		RealtimeInputConfig:      liveRealtimeInput(live),
		ContextWindowCompression: &genai.ContextWindowCompressionConfig{
			TriggerTokens: genai.Ptr(int64(liveCompressTrigger)),
			SlidingWindow: &genai.SlidingWindow{TargetTokens: genai.Ptr(int64(liveCompressTarget))},
		},
		SessionResumption: &genai.SessionResumptionConfig{},
	}
}

// liveVocabulary is the names Live's transcription should expect: the
// presence and listener names word by word, Kodama, and memorome titles.
func liveVocabulary(donor, listener string, titles []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[strings.ToLower(s)] || len(out) >= 100 {
			return
		}
		seen[strings.ToLower(s)] = true
		out = append(out, s)
	}
	add(kodamaName)
	for _, name := range []string{donor, listener} {
		for _, w := range strings.Fields(name) {
			add(w)
		}
	}
	for _, t := range titles {
		add(t)
	}
	return out
}

// liveRealtimeInput is Live's turn detection. With Kodama's activity marks
// it is off. Live's own detection, even at low end-of-speech sensitivity,
// ended "Can you just talk to me as her?" after "talk" and "Do you remember
// what I asked you before?" after "what I", with no pause in the audio
// there, in three of twelve test questions (20 Nov 2026).
func liveRealtimeInput(live *LiveDeps) *genai.RealtimeInputConfig {
	if live.Activity != nil {
		return &genai.RealtimeInputConfig{AutomaticActivityDetection: &genai.AutomaticActivityDetection{Disabled: true}}
	}
	return &genai.RealtimeInputConfig{AutomaticActivityDetection: &genai.AutomaticActivityDetection{
		SilenceDurationMs: genai.Ptr(int32(live.SilenceMs)),
	}}
}

// liveToolDeclarations are the Live engine's tools without the withheld
// ones: the presence's recall settings, as for the cascade.
func liveToolDeclarations(withheld []string) []*genai.FunctionDeclaration {
	schema := func(raw []byte) any {
		var v any
		_ = json.Unmarshal(raw, &v)
		return v
	}
	all := []*genai.FunctionDeclaration{
		{
			Name:                 "memorome_search",
			Description:          "Search compiled memorome pages about the person's life. Returns path, metadata, a matched excerpt and a relevance score. Always call this before making a factual claim about the person's life.",
			ParametersJsonSchema: schema(tools.MemoromeSearchSchema()),
			Behavior:             genai.BehaviorBlocking,
		},
		{
			Name:                 "memorome_read",
			Description:          "Read a compiled memorome page by its path. Returns the body and the page metadata.",
			ParametersJsonSchema: schema(tools.MemoromeReadSchema()),
			Behavior:             genai.BehaviorBlocking,
		},
	}
	return slices.DeleteFunc(all, func(d *genai.FunctionDeclaration) bool {
		return slices.Contains(withheld, d.Name)
	})
}

// liveSession is one Live engine session: the connection (replaced on a
// resumption), the turn being heard or answered, and the speaker.
type liveSession struct {
	vs      *VoiceSession
	deps    *LiveDeps
	cfg     *genai.LiveConnectConfig
	speaker *liveSpeaker

	mu      sync.Mutex
	conn    LiveConn
	resume  string // session resumption handle
	ended   chan error
	turn    *liveTurn
	pending map[string]bool
	// withheld are the tools this session does not offer. A call to one is
	// refused, as in the cascade.
	withheld []string
	// speechEnd is when the listener's last speech ended, by Kodama's VAD
	// or Live's report, and endSeq the activity it closed.
	speechEnd time.Time
	endSeq    int
	// seq counts the listener's activities (Kodama's VAD only), so a late
	// transcript of one stays with its turn.
	seq      int
	sendErrs int
}

// liveTurn is one listener utterance and Live's answer to it, or a turn
// Live spoke without one (the greeting, a continuation).
type liveTurn struct {
	id          string
	seq         int
	user        strings.Builder
	reply       strings.Builder
	heardAt     time.Time
	speechEnd   time.Time
	endFrom     string
	firstAudio  time.Time
	started     bool
	interrupted bool
	// cut is set when the listener talked over the answer: Live's audio for
	// it that is still on the way is dropped.
	cut bool
	out TurnOutcome
}

func (ls *liveSession) connect(ctx context.Context) error {
	cfg := *ls.cfg
	resume := *ls.cfg.SessionResumption
	resume.Handle = ls.resumeHandle()
	cfg.SessionResumption = &resume
	start := time.Now()
	conn, err := ls.deps.Dial(ctx, &cfg)
	if err != nil {
		return err
	}
	ended := make(chan error, 1)
	ls.mu.Lock()
	old := ls.conn
	ls.conn, ls.ended = conn, ended
	ls.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	slog.Info("live: connected", "session", ls.vs.sessionID, "ms", time.Since(start).Milliseconds(), "resumed", resume.Handle != "")
	go ls.receive(ctx, conn, ended)
	return nil
}

func (ls *liveSession) close() {
	ls.mu.Lock()
	conn := ls.conn
	ls.conn = nil
	ls.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (ls *liveSession) resumeHandle() string {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return ls.resume
}

func (ls *liveSession) current() LiveConn {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return ls.conn
}

func (ls *liveSession) sendAudio(frame []int16) {
	conn := ls.current()
	if conn == nil {
		return
	}
	pcm := make([]byte, len(frame)*2)
	for i, s := range frame {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s))
	}
	if err := conn.SendRealtime(genai.LiveRealtimeInput{Audio: &genai.Blob{MIMEType: liveInMIME, Data: pcm}}); err != nil {
		ls.mu.Lock()
		ls.sendErrs++
		n := ls.sendErrs
		ls.mu.Unlock()
		if n == 1 || n%250 == 0 {
			slog.Warn("live: send audio", "session", ls.vs.sessionID, "errors", n, "err", err)
		}
	}
}

// sendText puts a typed message or the greeting instruction to Live as a
// complete user turn.
func (ls *liveSession) sendText(text string) {
	conn := ls.current()
	if conn == nil {
		return
	}
	err := conn.SendClientContent(genai.LiveClientContentInput{
		Turns:        []*genai.Content{genai.NewContentFromText(text, genai.RoleUser)},
		TurnComplete: genai.Ptr(true),
	})
	if err != nil {
		slog.Warn("live: send text", "session", ls.vs.sessionID, "err", err)
	}
}

func (ls *liveSession) receive(ctx context.Context, conn LiveConn, ended chan<- error) {
	for {
		msg, err := conn.Receive()
		if err != nil {
			ended <- err
			return
		}
		ls.handle(ctx, conn, msg)
	}
}

// handle applies one server message. It runs on the receive goroutine.
func (ls *liveSession) handle(ctx context.Context, conn LiveConn, msg *genai.LiveServerMessage) {
	vs := ls.vs
	now := time.Now()
	if u := msg.SessionResumptionUpdate; u != nil && u.Resumable && u.NewHandle != "" {
		ls.mu.Lock()
		ls.resume = u.NewHandle
		ls.mu.Unlock()
	}
	if msg.GoAway != nil {
		slog.Info("live: go away", "session", vs.sessionID, "time_left", msg.GoAway.TimeLeft)
	}
	if u := msg.UsageMetadata; u != nil {
		usage.Record(usage.WithComponent(ctx, "realtime"), usage.Event{
			Provider: provider.ProviderGeminiLive, Model: ls.deps.Model,
			InputTokens: int64(u.PromptTokenCount), OutputTokens: int64(u.ResponseTokenCount + u.ThoughtsTokenCount),
			CachedTokens: int64(u.CachedContentTokenCount),
		})
	}
	if va := msg.VoiceActivity; va != nil && va.VoiceActivityType == genai.VoiceActivityTypeActivityStart && ls.speaker.playing(now) {
		// Live finishes generating long before the app finishes playing, so
		// it does not see the listener talk over the tail of an answer. Stop
		// the app here, as the cascade's energy barge-in does.
		ls.speaker.interrupt()
		vs.publishTtsStop()
	}
	if va := msg.VoiceActivity; va != nil && va.VoiceActivityType == genai.VoiceActivityTypeActivityEnd {
		ls.mu.Lock()
		ls.speechEnd = now
		if ls.turn != nil && ls.turn.firstAudio.IsZero() {
			ls.turn.speechEnd, ls.turn.endFrom = now, "activity_end"
		}
		ls.mu.Unlock()
	}
	if tc := msg.ToolCall; tc != nil {
		for _, fc := range tc.FunctionCalls {
			ls.mu.Lock()
			t := ls.turnLocked(now)
			ls.pending[fc.ID] = true
			ls.mu.Unlock()
			vs.publishToolCalled(fc.Name, fc.Args)
			go ls.answerTool(ctx, conn, t, fc)
		}
	}
	if cc := msg.ToolCallCancellation; cc != nil {
		ls.mu.Lock()
		for _, id := range cc.IDs {
			delete(ls.pending, id)
		}
		ls.mu.Unlock()
	}
	c := msg.ServerContent
	if c == nil {
		return
	}
	if c.TurnComplete || c.Interrupted || c.GenerationComplete || c.WaitingForInput {
		slog.Debug("live: server content", "session", vs.sessionID, "turn_complete", c.TurnComplete,
			"interrupted", c.Interrupted, "generation_complete", c.GenerationComplete, "waiting_for_input", c.WaitingForInput,
			"turn_complete_reason", string(c.TurnCompleteReason))
	}
	if c.InputTranscription != nil && c.InputTranscription.Text != "" {
		ls.mu.Lock()
		t := ls.turn
		// New speech after Live has answered starts the next turn. With
		// Kodama's activity marks a late transcript of the same activity
		// still belongs to the turn being answered.
		if t == nil || (!t.firstAudio.IsZero() && (ls.deps.Activity == nil || t.seq != ls.seq)) {
			if t != nil {
				ls.finishLocked(ctx, t, now)
			}
			t = ls.newTurnLocked(now)
		}
		t.user.WriteString(c.InputTranscription.Text)
		if t.endFrom == "" || (t.endFrom == "transcript" && t.firstAudio.IsZero()) {
			t.speechEnd, t.endFrom = now, "transcript"
		}
		ls.mu.Unlock()
	}
	if c.ModelTurn != nil {
		for _, p := range c.ModelTurn.Parts {
			if p.InlineData == nil || len(p.InlineData.Data) == 0 {
				continue
			}
			ls.mu.Lock()
			t := ls.turnLocked(now)
			if t.cut {
				ls.mu.Unlock()
				continue
			}
			first := t.firstAudio.IsZero()
			if first {
				t.firstAudio = now
			}
			ls.mu.Unlock()
			if first {
				ls.startedSpeaking(t)
			}
			ls.speaker.add(p.InlineData.Data)
		}
	}
	if c.OutputTranscription != nil && c.OutputTranscription.Text != "" {
		ls.mu.Lock()
		ls.turnLocked(now).reply.WriteString(c.OutputTranscription.Text)
		ls.mu.Unlock()
	}
	if c.Interrupted {
		ls.speaker.interrupt()
		vs.publishTtsStop()
		ls.mu.Lock()
		if t := ls.turn; t != nil {
			t.interrupted = true
			ls.finishLocked(ctx, t, now)
		}
		ls.mu.Unlock()
	}
	if c.TurnComplete {
		ls.speaker.flush()
		ls.mu.Lock()
		if t := ls.turn; t != nil {
			// A turn Live ends without speech is finished too, or the next
			// question would join it.
			ls.finishLocked(ctx, t, now)
		}
		ls.mu.Unlock()
	}
}

// turnLocked returns the turn being answered, starting one when Live speaks
// with no listener speech before it (the greeting, a continuation).
func (ls *liveSession) turnLocked(now time.Time) *liveTurn {
	if ls.turn == nil {
		return ls.newTurnLocked(now)
	}
	return ls.turn
}

func (ls *liveSession) newTurnLocked(now time.Time) *liveTurn {
	ls.turn = &liveTurn{
		id:      fmt.Sprintf("%s-%d", ls.vs.sessionID[:min(len(ls.vs.sessionID), 8)], now.UnixNano()),
		seq:     ls.seq,
		heardAt: now,
	}
	if ls.deps.Activity != nil && ls.endSeq == ls.seq && !ls.speechEnd.IsZero() {
		ls.turn.speechEnd, ls.turn.endFrom = ls.speechEnd, "kodama_vad"
	}
	return ls.turn
}

// activity opens (start) or closes the listener's turn for Live, from
// Kodama's VAD. It runs on the Run goroutine.
func (ls *liveSession) activity(start bool, preroll [][]int16) {
	conn := ls.current()
	if conn == nil {
		return
	}
	now := time.Now()
	if start {
		if ls.speaker.playing(now) {
			// Talking over Kodama: stop the app, as the cascade's barge-in does.
			ls.cut()
		}
		ls.mu.Lock()
		ls.seq++
		ls.mu.Unlock()
		if err := conn.SendRealtime(genai.LiveRealtimeInput{ActivityStart: &genai.ActivityStart{}}); err != nil {
			slog.Warn("live: activity start", "session", ls.vs.sessionID, "err", err)
		}
		for _, f := range preroll {
			ls.sendAudio(f)
		}
		return
	}
	if err := conn.SendRealtime(genai.LiveRealtimeInput{ActivityEnd: &genai.ActivityEnd{}}); err != nil {
		slog.Warn("live: activity end", "session", ls.vs.sessionID, "err", err)
	}
	ls.mu.Lock()
	ls.speechEnd, ls.endSeq = now, ls.seq
	if t := ls.turn; t != nil && t.seq == ls.seq && t.firstAudio.IsZero() {
		t.speechEnd, t.endFrom = now, "kodama_vad"
	}
	ls.mu.Unlock()
}

// cut stops the answer the listener is talking over: the app stops it, and
// the audio of it that Live sends before it hears the interruption is
// dropped.
func (ls *liveSession) cut() {
	ls.speaker.interrupt()
	ls.vs.publishTtsStop()
	ls.mu.Lock()
	if t := ls.turn; t != nil && !t.firstAudio.IsZero() {
		t.cut = true
	}
	ls.mu.Unlock()
}

// startedSpeaking publishes what the cascade publishes when a reply starts:
// the listener's transcript, turn.started and agent.state speaking.
func (ls *liveSession) startedSpeaking(t *liveTurn) {
	ls.mu.Lock()
	user := strings.TrimSpace(t.user.String())
	t.started = true
	ls.mu.Unlock()
	if user != "" {
		ls.vs.publishTranscript("user", user)
		ls.vs.publishTurnStarted(t.id, user)
	}
	ls.vs.publishAgentState("speaking")
}

// finishLocked records a turn that Live has finished or that the listener
// interrupted, and clears it.
func (ls *liveSession) finishLocked(ctx context.Context, t *liveTurn, now time.Time) {
	if ls.turn == t {
		ls.turn = nil
	}
	user := strings.TrimSpace(t.user.String())
	reply := strings.TrimSpace(t.reply.String())
	out := t.out
	out.Reply, out.RawReply = reply, reply
	out.Addressed = true
	switch {
	case user == "":
		out.Kind = "live_unprompted"
	case reply == "":
		// Live heard the listener and chose not to answer.
		out.Kind, out.Addressed = "live_silent", false
	default:
		out.Kind = "user"
	}
	var firstMs int64 = -1
	if !t.firstAudio.IsZero() && !t.speechEnd.IsZero() {
		firstMs = t.firstAudio.Sub(t.speechEnd).Milliseconds()
	}
	slog.Info("live.turn",
		"session", ls.vs.sessionID, "turn_id", t.id,
		"first_audio_ms", firstMs, "measured_from", t.endFrom,
		"answer_ms", now.Sub(t.heardAt).Milliseconds(),
		"user_chars", len(user), "reply_chars", len(reply),
		"tools", len(out.ToolCalls), "interrupted", t.interrupted)
	go ls.record(context.WithoutCancel(ctx), t.id, user, out, t.interrupted)
}

func (ls *liveSession) record(ctx context.Context, turnID, user string, out TurnOutcome, interrupted bool) {
	vs := ls.vs
	if out.Reply != "" {
		vs.publishTranscript("agent", out.Reply)
	}
	if user == "" {
		// The greeting or a continuation: the cascade does not store these
		// as turns either.
		vs.publishAgentState("listening")
		return
	}
	errMsg := ""
	if interrupted {
		errMsg = "interrupted by the listener"
	}
	if err := vs.persistTurn(ctx, turnID, user, out, errMsg); err != nil {
		slog.Warn("live: persist turn", "session", vs.sessionID, "turn_id", turnID, "err", err)
	}
	// Live finishes a turn when it has generated it, seconds before the app
	// has played it. turn.completed and listening wait for the playback, as
	// in the cascade; on dev the e2e moved on at "listening" and the last
	// clip of every answer was cut off (24 Nov 2026).
	ls.speaker.waitPlayed(ctx, 2*time.Minute)
	vs.publishTurnCompleted(turnID, out)
	ls.mu.Lock()
	answering := ls.turn != nil && !ls.turn.firstAudio.IsZero()
	ls.mu.Unlock()
	if !answering {
		vs.publishAgentState("listening")
	}
}

// answerTool runs one tool call and sends its result. Search and read block
// Live's answer: they answer locally in a few milliseconds. (Non-blocking
// calls answered SILENT ended Live's turn without speech, and blocking cite
// and abstain calls held the answer back by seconds, 20 Nov 2026.)
func (ls *liveSession) answerTool(ctx context.Context, conn LiveConn, t *liveTurn, fc *genai.FunctionCall) {
	vs := ls.vs
	start := time.Now()
	result := ls.runTool(ctx, t, fc)
	resp := &genai.FunctionResponse{ID: fc.ID, Name: fc.Name, Response: result}
	ls.mu.Lock()
	cancelled := !ls.pending[fc.ID]
	delete(ls.pending, fc.ID)
	t.out.ToolCalls = append(t.out.ToolCalls, ToolCallRecord{Name: fc.Name, Args: fc.Args})
	ls.mu.Unlock()
	if cancelled {
		slog.Info("live: tool call cancelled before it was answered", "session", vs.sessionID, "tool", fc.Name)
		return
	}
	if err := conn.SendToolResponse(genai.LiveToolResponseInput{FunctionResponses: []*genai.FunctionResponse{resp}}); err != nil {
		slog.Warn("live: tool response", "session", vs.sessionID, "tool", fc.Name, "err", err)
	}
	_, failed := result["error"]
	slog.Info("live: tool answered", "session", vs.sessionID, "tool", fc.Name, "args", fc.Args,
		"ms", time.Since(start).Milliseconds(), "failed", failed)
}

func (ls *liveSession) runTool(ctx context.Context, t *liveTurn, fc *genai.FunctionCall) map[string]any {
	toolCtx := tools.WithSessionContext(ctx, ls.vs.sessionContext())
	var out any
	var err error
	_ = telemetry.Run(toolCtx, "kodama.tool."+fc.Name, func(spanCtx context.Context) error {
		if slices.Contains(ls.withheld, fc.Name) {
			err = fmt.Errorf("tool %q not found", fc.Name)
			return err
		}
		switch fc.Name {
		case "memorome_search":
			var in tools.MemoromeSearchInput
			if err = decodeArgs(fc.Args, &in); err == nil {
				var found tools.MemoromeSearchOutput
				found, err = tools.SearchPages(spanCtx, in)
				out = liveSearchResult(found)
				ls.mu.Lock()
				t.out.Searched = true
				t.out.SearchQueries = append(t.out.SearchQueries, in.Query)
				ls.mu.Unlock()
			}
		case "memorome_read":
			var in tools.MemoromeReadInput
			if err = decodeArgs(fc.Args, &in); err == nil {
				out, err = tools.ReadPage(spanCtx, in)
				ls.mu.Lock()
				t.out.ReadPaths = append(t.out.ReadPaths, in.Path)
				if err == nil && !slices.Contains(t.out.CitePaths, in.Path) {
					// Live has no cite tool. A page it read is what the
					// answer rests on, as a read is on the cascade
					// (recordToolSideEffects); without this every Live turn
					// had empty cite_paths.
					t.out.CitePaths = append(t.out.CitePaths, in.Path)
				}
				ls.mu.Unlock()
			}
		default:
			err = fmt.Errorf("unknown tool %q", fc.Name)
		}
		return err
	}, telemetry.WithNamespace("tools"), telemetry.WithAttributes(
		attribute.String("kodama.operation", "tool"),
		attribute.String("gen_ai.tool.name", fc.Name),
	))
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	result := map[string]any{}
	raw, _ := json.Marshal(out)
	if json.Unmarshal(raw, &result) != nil {
		result = map[string]any{"result": string(raw)}
	}
	return result
}

func decodeArgs(args map[string]any, into any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// liveSpeaker passes Live's 24 kHz PCM stream on to the listener. With a
// voice track it streams it in real time (voiceTrack). Without one it sends
// tts.audio clips, which the listener app plays one after another: the first
// clip of a turn is short (low latency) and later ones longer (fewer seams),
// each cut at the quietest frame near its target length. Live delivers at
// about real time, so every clip longer than the one before leaves the app
// waiting: on dev each answer had about 1.7 s of gaps in its first three
// seconds (24 Nov 2026), hence the track. A client without a clip queue
// gets the whole turn as one clip.
type liveSpeaker struct {
	vs  *VoiceSession
	in  chan speakerItem
	gen atomic.Int64
	// track, when set, carries the voice instead of clips.
	track *voiceTrack
	// cancel stops the clip being sent when the listener interrupts.
	mu     sync.Mutex
	cancel context.CancelFunc
	// playedUntil is when the app finishes playing what was sent: clips
	// play one after another from when each arrives.
	playedUntil time.Time
	// sending is true while a clip is being sent.
	sending bool
	// muteFor holds Kodama's VAD muted while the app plays, so Kodama's own
	// voice in the listener's microphone is not taken for the listener; a
	// loud barge-in still gets through. Nil when Live detects speech itself.
	// With the track, muteFor starts the mute and extendMute moves its end
	// as audio arrives; muteUntil is the end last asked for.
	muteFor    func(time.Duration)
	extendMute func(time.Duration)
	muteUntil  time.Time
	// clock is the speaker's time: when a clip was sent and how much of
	// the answer is left to play. Nil is time.Now; tests set a fixed clock
	// so that what they assert does not depend on how fast clips are sent.
	clock func() time.Time
}

func (s *liveSpeaker) now() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

// playing reports whether the app is still playing an answer at now.
func (s *liveSpeaker) playing(now time.Time) bool {
	if s.track != nil {
		return s.track.busy(now)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.playedUntil)
}

// waitPlayed returns once every clip queued so far has been sent and the
// app has played it, the listener interrupted, ctx ends, or max passes.
func (s *liveSpeaker) waitPlayed(ctx context.Context, max time.Duration) {
	gen := s.gen.Load()
	// The cap is real time, whatever the speaker's clock says.
	deadline := time.Now().Add(max)
	for {
		now := s.now()
		if s.track != nil {
			if (len(s.in) == 0 && !s.track.busy(now)) || s.gen.Load() != gen || time.Now().After(deadline) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(50 * time.Millisecond):
			}
			continue
		}
		s.mu.Lock()
		busy := s.sending || len(s.in) > 0
		left := s.playedUntil.Sub(now)
		s.mu.Unlock()
		if (!busy && left <= 0) || s.gen.Load() != gen || time.Now().After(deadline) {
			return
		}
		wait := 50 * time.Millisecond
		if !busy && left < wait {
			wait = left
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

type speakerItem struct {
	gen   int64
	pcm   []byte
	flush bool
}

// Clip lengths in bytes of 24 kHz 16-bit mono audio.
var liveClipTargets = []int{liveOutRate * 2 * 300 / 1000, liveOutRate * 2, liveOutRate * 2 * 2}

func newLiveSpeaker(vs *VoiceSession) *liveSpeaker {
	return &liveSpeaker{vs: vs, in: make(chan speakerItem, 1024)}
}

func (s *liveSpeaker) add(pcm []byte) {
	s.in <- speakerItem{gen: s.gen.Load(), pcm: append([]byte(nil), pcm...)}
}

func (s *liveSpeaker) flush() { s.in <- speakerItem{gen: s.gen.Load(), flush: true} }

// interrupt drops every clip not yet sent, and the one being sent.
func (s *liveSpeaker) interrupt() {
	s.gen.Add(1)
	if s.track != nil {
		s.track.clear()
	}
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.playedUntil = time.Time{}
	s.muteUntil = time.Time{}
	s.mu.Unlock()
}

func (s *liveSpeaker) run(ctx context.Context) {
	var buf []byte
	var gen int64
	clips := 0
	for {
		var item speakerItem
		select {
		case <-ctx.Done():
			return
		case item = <-s.in:
		}
		if item.gen != gen {
			buf, gen, clips = nil, item.gen, 0
		}
		if item.gen != s.gen.Load() {
			continue
		}
		if s.track != nil {
			if len(item.pcm) > 0 {
				s.track.add(item.pcm)
				s.holdMute(s.now())
			}
			if item.flush {
				s.track.endAnswer()
			}
			continue
		}
		buf = append(buf, item.pcm...)
		queue := s.vs.ttsQueue.Load()
		for queue && len(buf) > 0 {
			target := liveClipTargets[min(clips, len(liveClipTargets)-1)]
			if len(buf) < target {
				break
			}
			cut := quietCut(buf, target)
			s.send(ctx, buf[:cut], item.gen)
			buf = append([]byte(nil), buf[cut:]...)
			clips++
		}
		if item.flush {
			if len(buf) > 0 {
				s.send(ctx, buf, item.gen)
			}
			buf, clips = nil, 0
		}
	}
}

// holdMute keeps Kodama's VAD muted until the listener has heard what the
// track has queued. A new mute starts with MuteFor; while it lasts, its end
// moves with ExtendMute, which keeps the run of loud frames a barge-in is
// counting. The end moves only in steps of 100 ms or more.
func (s *liveSpeaker) holdMute(now time.Time) {
	if s.muteFor == nil {
		return
	}
	rem := s.track.remaining(now) + voiceMuteSlack
	end := now.Add(rem)
	s.mu.Lock()
	fresh := !now.Before(s.muteUntil)
	move := fresh || end.Sub(s.muteUntil) >= 100*time.Millisecond
	if move {
		s.muteUntil = end
	}
	s.mu.Unlock()
	switch {
	case fresh:
		s.muteFor(rem)
	case move && s.extendMute != nil:
		s.extendMute(rem)
	}
}

// voiceMuteSlack keeps the VAD muted a little past the end of the voice the
// listener hears: the tail of Kodama's voice in their room.
const voiceMuteSlack = 150 * time.Millisecond

func (s *liveSpeaker) send(ctx context.Context, pcm []byte, gen int64) {
	if gen != s.gen.Load() {
		return
	}
	clipCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.cancel, s.sending = cancel, true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.cancel, s.sending = nil, false
		s.mu.Unlock()
		cancel()
	}()
	if s.vs.sendTtsAudio(clipCtx, wrapWAV(pcm, liveOutRate)) {
		return // interrupted: not played
	}
	now := s.now()
	s.mu.Lock()
	if gen != s.gen.Load() {
		// The listener interrupted after the last chunk went out:
		// interrupt has cleared what is playing, and this clip is not.
		s.mu.Unlock()
		return
	}
	start := now
	if s.playedUntil.After(now) {
		start = s.playedUntil
	}
	s.playedUntil = start.Add(time.Duration(len(pcm)) * time.Second / (liveOutRate * 2))
	remaining := s.playedUntil.Sub(now)
	mute := s.muteFor
	s.mu.Unlock()
	if mute != nil {
		mute(remaining)
	}
}

// quietCut returns where to end a clip of about target bytes: the middle of
// the quietest 20 ms frame within 150 ms of target, on a sample boundary.
func quietCut(pcm []byte, target int) int {
	const frame = liveOutRate * 2 * 20 / 1000
	const reach = liveOutRate * 2 * 150 / 1000
	lo, hi := max(frame, target-reach), min(len(pcm)-frame, target+reach)
	best, bestRMS := min(target, len(pcm)), math.MaxFloat64
	for at := lo; at <= hi; at += frame / 2 {
		var sum float64
		for i := at; i+1 < at+frame; i += 2 {
			v := float64(int16(binary.LittleEndian.Uint16(pcm[i:])))
			sum += v * v
		}
		if rms := math.Sqrt(sum / (frame / 2)); rms < bestRMS {
			best, bestRMS = at+frame/2, rms
		}
	}
	return best &^ 1
}

// wrapWAV prepends a RIFF header for mono 16-bit PCM at rate.
func wrapWAV(pcm []byte, rate int) []byte {
	var b bytes.Buffer
	b.Grow(44 + len(pcm))
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+len(pcm)))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v) // fmt chunk: size, PCM, mono, rate, byte rate, block align, bits
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(pcm)))
	b.Write(pcm)
	return b.Bytes()
}

var errLiveNotConfigured = errors.New("live engine: no dialer")
