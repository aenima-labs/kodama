// cspell:words Kore nonblocking wavs worktree

// Command live-spike streams recorded listener questions into one Gemini Live
// session on Vertex and records, for each question, how long after the end
// of speech the first reply audio arrived, what the model heard and said,
// its tool calls and its token usage. It is a measurement spike for the
// Live variant of Kodama, not part of the product.
//
// The session gets Kodama's default friend prompt for the presence, the
// presence's compiled synthesis as the brief, and (unless -tools=none) two
// file-backed tools over the starter memorome: memorome_search and
// memorome_read. Questions are streamed at real-time pace in 20 ms frames,
// followed by silence, as an open microphone would send them.
//
//	go run ./cmd/live-spike -location us-central1 -tools nonblocking \
//	  -wav ../demo/out/20261115T221418Z-e2e/wav/starter1.wav,... -out /tmp/live-run
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/prompts"
	"google.golang.org/genai"
)

const (
	inRate      = 16000
	outRate     = 24000
	frameMs     = 20
	frameBytes  = inRate * 2 * frameMs / 1000
	quietAfter  = 2500 * time.Millisecond // no model audio for this long after a turn ends: the answer is over
	turnTimeout = 60 * time.Second
)

type segment struct {
	StartMs    int64   `json:"start_ms"`
	EndMs      int64   `json:"end_ms"`
	AudioSec   float64 `json:"audio_s"`
	Transcript string  `json:"transcript"`
}

type toolReport struct {
	Name       string         `json:"name"`
	Args       map[string]any `json:"args"`
	CalledMs   int64          `json:"called_ms"`
	AnsweredMs int64          `json:"answered_ms"`
	Result     string         `json:"result"`
	Cancelled  bool           `json:"cancelled,omitempty"`
}

type usage struct {
	PromptTokens   int32            `json:"prompt_tokens"`
	ResponseTokens int32            `json:"response_tokens"`
	ThoughtTokens  int32            `json:"thought_tokens"`
	ToolUseTokens  int32            `json:"tool_use_tokens"`
	PromptByMod    map[string]int32 `json:"prompt_by_modality"`
	ResponseByMod  map[string]int32 `json:"response_by_modality"`
}

type turnReport struct {
	Question        string       `json:"question"`
	SpeechSec       float64      `json:"speech_s"`
	HeardTranscript string       `json:"heard"`
	FirstAudioMs    int64        `json:"first_audio_ms"` // end of speech → first reply audio; -1 if none
	LastAudioEndMs  int64        `json:"last_turn_complete_ms"`
	ReplyAudioSec   float64      `json:"reply_audio_s"`
	Segments        []*segment   `json:"segments"`
	Tools           []toolReport `json:"tools"`
	Interrupted     bool         `json:"interrupted,omitempty"`
	Usage           usage        `json:"usage"`
	Notes           []string     `json:"notes,omitempty"`
}

type runReport struct {
	Model    string        `json:"model"`
	Location string        `json:"location"`
	Tools    string        `json:"tools"`
	Voice    string        `json:"voice"`
	SilenceM int           `json:"silence_duration_ms"`
	ToolWait int           `json:"tool_delay_ms"`
	Started  time.Time     `json:"started"`
	Turns    []*turnReport `json:"turns"`
}

// spike holds one live session and the turn being measured.
type spike struct {
	sess     *genai.Session
	sendMu   sync.Mutex
	mu       sync.Mutex
	turn     *turnReport
	speechAt time.Time // end of this turn's speech; zero before it ends
	seg      *segment
	pending  map[string]bool // tool calls not answered yet
	lastOut  time.Time       // last model audio or turn end
	audio    bytes.Buffer    // reply audio of this turn
	mode     string
	delay    time.Duration
	mem      *memorome
	done     chan error
}

func main() {
	project := flag.String("project", "kodama-500509", "GCP project (Vertex, ADC)")
	location := flag.String("location", "us-central1", "Vertex location; Live is not served on global")
	model := flag.String("model", "gemini-3.8-live", "Live model id")
	tools := flag.String("tools", "nonblocking", "none | blocking | nonblocking")
	voice := flag.String("voice", "Kore", "prebuilt voice")
	silence := flag.Int("silence-ms", 800, "server VAD end-of-speech silence")
	toolDelay := flag.Int("tool-delay-ms", 300, "added before each tool result, for Kodama's hosted retrieval")
	wavs := flag.String("wav", "", "comma-separated 16 kHz mono 16-bit WAV questions, asked in order in one session")
	memRoot := flag.String("memorome", "../data/memorome-starter/donor-aina", "presence memorome folder")
	donor := flag.String("donor", "Aina Kaarnisto", "presence display name")
	listener := flag.String("listener", "Kaisa Kaarnisto (daughter)", "who is speaking")
	outDir := flag.String("out", "", "report folder")
	check := flag.Bool("check", false, "only connect and say hello, to find a working location")
	flag.Parse()

	ctx := context.Background()
	client, err := genai.NewClient(ctx, &genai.ClientConfig{Backend: genai.BackendVertexAI, Project: *project, Location: *location})
	if err != nil {
		log.Fatal(err)
	}
	if *check {
		checkLocation(ctx, client, *model, *location)
		return
	}
	if *wavs == "" || *outDir == "" {
		log.Fatal("-wav and -out are required")
	}
	mem, err := loadMemorome(*memRoot)
	if err != nil {
		log.Fatal(err)
	}
	system, err := systemInstruction(*memRoot, *donor, *listener, *tools != "none")
	if err != nil {
		log.Fatal(err)
	}
	cfg := &genai.LiveConnectConfig{
		ResponseModalities: []genai.Modality{genai.ModalityAudio},
		SpeechConfig: &genai.SpeechConfig{VoiceConfig: &genai.VoiceConfig{
			PrebuiltVoiceConfig: &genai.PrebuiltVoiceConfig{VoiceName: *voice},
		}},
		SystemInstruction:        genai.NewContentFromText(system, genai.RoleUser),
		InputAudioTranscription:  &genai.AudioTranscriptionConfig{CustomVocabulary: []string{"Aina", "Kaarnisto", "Kaisa", "Kodama", "Elias", "Mikko", "Eero", "Martta", "Pyhäjärvi", "Kutomo"}},
		OutputAudioTranscription: &genai.AudioTranscriptionConfig{},
		RealtimeInputConfig: &genai.RealtimeInputConfig{AutomaticActivityDetection: &genai.AutomaticActivityDetection{
			SilenceDurationMs: genai.Ptr(int32(*silence)),
		}},
	}
	if *tools != "none" {
		cfg.Tools = []*genai.Tool{{FunctionDeclarations: toolDecls(*tools == "nonblocking")}}
	}

	report := &runReport{Model: *model, Location: *location, Tools: *tools, Voice: *voice, SilenceM: *silence, ToolWait: *toolDelay, Started: time.Now().UTC()}
	connectStart := time.Now()
	sess, err := client.Live.Connect(ctx, *model, cfg)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer sess.Close()
	log.Printf("connected in %d ms", time.Since(connectStart).Milliseconds())

	s := &spike{sess: sess, pending: map[string]bool{}, mode: *tools, delay: time.Duration(*toolDelay) * time.Millisecond, mem: mem, done: make(chan error, 1)}
	go s.receive()

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		log.Fatal(err)
	}
	// A second of silence first, as a mic that has just opened.
	s.streamSilence(time.Second)
	for _, path := range strings.Split(*wavs, ",") {
		pcm, err := readWAV(path)
		if err != nil {
			log.Fatal(err)
		}
		t := &turnReport{Question: filepath.Base(path), SpeechSec: float64(len(pcm)) / (inRate * 2), FirstAudioMs: -1}
		s.mu.Lock()
		s.turn, s.speechAt, s.seg = t, time.Time{}, nil
		s.audio.Reset()
		s.mu.Unlock()
		report.Turns = append(report.Turns, t)

		s.streamPCM(pcm)
		s.mu.Lock()
		s.speechAt = time.Now()
		s.lastOut = s.speechAt
		s.mu.Unlock()
		if err := s.waitAnswer(); err != nil {
			t.Notes = append(t.Notes, err.Error())
			log.Printf("%s: %v", t.Question, err)
		}
		s.mu.Lock()
		reply := append([]byte(nil), s.audio.Bytes()...)
		s.mu.Unlock()
		if err := writeWAV(filepath.Join(*outDir, strings.TrimSuffix(t.Question, ".wav")+"-reply.wav"), reply, outRate); err != nil {
			log.Print(err)
		}
		log.Printf("%s: first audio %d ms, %d segment(s), %d tool call(s), heard %q", t.Question, t.FirstAudioMs, len(t.Segments), len(t.Tools), t.HeardTranscript)
		s.streamSilence(time.Second)
	}
	raw, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(filepath.Join(*outDir, "report.json"), raw, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Print(summary(report))
}

func checkLocation(ctx context.Context, client *genai.Client, model, location string) {
	start := time.Now()
	sess, err := client.Live.Connect(ctx, model, &genai.LiveConnectConfig{ResponseModalities: []genai.Modality{genai.ModalityAudio}})
	if err != nil {
		fmt.Printf("%s %s: connect failed after %d ms: %v\n", model, location, time.Since(start).Milliseconds(), err)
		return
	}
	defer sess.Close()
	connected := time.Since(start)
	if err := sess.SendRealtimeInput(genai.LiveRealtimeInput{Text: "Say hello in three words."}); err != nil {
		fmt.Printf("%s %s: send failed: %v\n", model, location, err)
		return
	}
	sent := time.Now()
	for {
		msg, err := sess.Receive()
		if err != nil {
			fmt.Printf("%s %s: receive failed: %v\n", model, location, err)
			return
		}
		if msg.ServerContent != nil && msg.ServerContent.ModelTurn != nil {
			for _, p := range msg.ServerContent.ModelTurn.Parts {
				if p.InlineData != nil {
					fmt.Printf("%s %s: OK, connected in %d ms, first audio %d ms after the text (%s)\n",
						model, location, connected.Milliseconds(), time.Since(sent).Milliseconds(), p.InlineData.MIMEType)
					return
				}
			}
		}
	}
}

func (s *spike) send(in genai.LiveRealtimeInput) {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if err := s.sess.SendRealtimeInput(in); err != nil {
		log.Fatalf("send: %v", err)
	}
}

// streamPCM sends audio in 20 ms frames at real-time pace.
func (s *spike) streamPCM(pcm []byte) {
	tick := time.NewTicker(frameMs * time.Millisecond)
	defer tick.Stop()
	for off := 0; off < len(pcm); off += frameBytes {
		end := min(off+frameBytes, len(pcm))
		s.send(genai.LiveRealtimeInput{Audio: &genai.Blob{MIMEType: "audio/pcm;rate=16000", Data: pcm[off:end]}})
		<-tick.C
	}
}

func (s *spike) streamSilence(d time.Duration) {
	s.streamPCM(make([]byte, int(d/time.Millisecond)*inRate*2/1000))
}

// waitAnswer keeps the mic open (silence) until the model has finished every
// turn it started for this question, no tool call is outstanding, and no
// audio has come for quietAfter.
func (s *spike) waitAnswer() error {
	deadline := time.Now().Add(turnTimeout)
	silence := make([]byte, frameBytes)
	tick := time.NewTicker(frameMs * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-s.done:
			return fmt.Errorf("session ended: %w", err)
		case <-tick.C:
		}
		s.send(genai.LiveRealtimeInput{Audio: &genai.Blob{MIMEType: "audio/pcm;rate=16000", Data: silence}})
		s.mu.Lock()
		answered := s.turn.FirstAudioMs >= 0 && s.seg == nil && len(s.pending) == 0 && time.Since(s.lastOut) > quietAfter
		s.mu.Unlock()
		if answered {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("no complete answer within 60 s")
		}
	}
}

func (s *spike) sinceSpeech(now time.Time) int64 {
	if s.speechAt.IsZero() {
		return -1 // still speaking: the model began before the end of speech
	}
	return now.Sub(s.speechAt).Milliseconds()
}

func (s *spike) receive() {
	for {
		msg, err := s.sess.Receive()
		if err != nil {
			s.done <- err
			return
		}
		now := time.Now()
		s.mu.Lock()
		t := s.turn
		if t == nil {
			s.mu.Unlock()
			continue
		}
		if u := msg.UsageMetadata; u != nil {
			addUsage(&t.Usage, u)
		}
		if msg.GoAway != nil {
			t.Notes = append(t.Notes, "go away: "+msg.GoAway.TimeLeft.String())
		}
		if c := msg.ServerContent; c != nil {
			if c.InputTranscription != nil {
				t.HeardTranscript += c.InputTranscription.Text
			}
			if c.ModelTurn != nil {
				for _, p := range c.ModelTurn.Parts {
					if p.InlineData == nil || len(p.InlineData.Data) == 0 {
						continue
					}
					if s.seg == nil {
						s.seg = &segment{StartMs: s.sinceSpeech(now)}
						t.Segments = append(t.Segments, s.seg)
						if t.FirstAudioMs < 0 {
							t.FirstAudioMs = s.seg.StartMs
						}
					}
					sec := float64(len(p.InlineData.Data)) / (outRate * 2)
					s.seg.AudioSec += sec
					t.ReplyAudioSec += sec
					s.audio.Write(p.InlineData.Data)
					s.lastOut = now
				}
			}
			if c.OutputTranscription != nil && s.seg != nil {
				s.seg.Transcript += c.OutputTranscription.Text
			}
			if c.Interrupted {
				t.Interrupted = true
			}
			if c.TurnComplete {
				if s.seg != nil {
					s.seg.EndMs = s.sinceSpeech(now)
					t.LastAudioEndMs = s.seg.EndMs
				}
				s.seg = nil
				s.lastOut = now
			}
		}
		if tc := msg.ToolCall; tc != nil {
			for _, fc := range tc.FunctionCalls {
				i := len(t.Tools)
				t.Tools = append(t.Tools, toolReport{Name: fc.Name, Args: fc.Args, CalledMs: s.sinceSpeech(now)})
				s.pending[fc.ID] = true
				go s.answerTool(t, i, fc)
			}
		}
		if cc := msg.ToolCallCancellation; cc != nil {
			for _, id := range cc.IDs {
				delete(s.pending, id)
				t.Notes = append(t.Notes, "tool call cancelled: "+id)
			}
		}
		s.mu.Unlock()
	}
}

func (s *spike) answerTool(t *turnReport, i int, fc *genai.FunctionCall) {
	time.Sleep(s.delay)
	result := s.mem.call(fc.Name, fc.Args)
	resp := &genai.FunctionResponse{ID: fc.ID, Name: fc.Name, Response: map[string]any{"result": result}}
	if s.mode == "nonblocking" {
		resp.Scheduling = genai.FunctionResponseSchedulingWhenIdle
	}
	s.sendMu.Lock()
	err := s.sess.SendToolResponse(genai.LiveToolResponseInput{FunctionResponses: []*genai.FunctionResponse{resp}})
	s.sendMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.pending, fc.ID)
	s.lastOut = time.Now()
	t.Tools[i].AnsweredMs = s.sinceSpeech(time.Now())
	t.Tools[i].Result = clip(result, 300)
	if err != nil {
		t.Notes = append(t.Notes, "tool response: "+err.Error())
	}
}

func addUsage(u *usage, m *genai.UsageMetadata) {
	u.PromptTokens += m.PromptTokenCount
	u.ResponseTokens += m.ResponseTokenCount
	u.ThoughtTokens += m.ThoughtsTokenCount
	u.ToolUseTokens += m.ToolUsePromptTokenCount
	if u.PromptByMod == nil {
		u.PromptByMod, u.ResponseByMod = map[string]int32{}, map[string]int32{}
	}
	for _, d := range m.PromptTokensDetails {
		u.PromptByMod[string(d.Modality)] += d.TokenCount
	}
	for _, d := range m.ResponseTokensDetails {
		u.ResponseByMod[string(d.Modality)] += d.TokenCount
	}
}

func toolDecls(nonBlocking bool) []*genai.FunctionDeclaration {
	behavior := genai.BehaviorBlocking
	if nonBlocking {
		behavior = genai.BehaviorNonBlocking
	}
	return []*genai.FunctionDeclaration{
		{
			Name:        "memorome_search",
			Description: "Search the compiled memories of the person you are speaking about. Returns page paths with a matching excerpt. Always call this before making a factual claim about their life.",
			Parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"query": {Type: genai.TypeString, Description: "What to look for, in plain words."},
			}, Required: []string{"query"}},
			Behavior: behavior,
		},
		{
			Name:        "memorome_read",
			Description: "Read one memory page in full by the path memorome_search returned.",
			Parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"path": {Type: genai.TypeString, Description: "Page path, for example compiled/events/founding-1986.md."},
			}, Required: []string{"path"}},
			Behavior: behavior,
		},
	}
}

func systemInstruction(memRoot, donor, listener string, tools bool) (string, error) {
	friend, err := prompts.FillRole(prompts.Factory("friend"), donor)
	if err != nil {
		return "", err
	}
	brief, err := os.ReadFile(filepath.Join(memRoot, "compiled/synthesis/current.md"))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(friend)
	b.WriteString("\n\n# This session\n\nYou are talking with " + listener + ". Address them by name.\n")
	b.WriteString("There is no working-memory block in this session: the brief below takes its place. ")
	if tools {
		b.WriteString("Your tools are memorome_search and memorome_read. There is no cite or abstain tool: when the memories do not hold the answer, say so plainly.\n")
	} else {
		b.WriteString("You have no tools: answer from the brief, and when it does not hold the answer, say so plainly.\n")
	}
	b.WriteString("\n# Brief\n\n")
	b.Write(brief)
	return b.String(), nil
}

// memorome is the presence's markdown pages, searched by word overlap. It
// stands in for Kodama's FTS5 + embedding search in this spike.
type memorome struct {
	pages map[string]string
}

func loadMemorome(root string) (*memorome, error) {
	m := &memorome{pages: map[string]string{}}
	err := filepath.WalkDir(filepath.Join(root, "compiled"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") || strings.Contains(path, "/kodama/") {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		m.pages[rel] = string(body)
		return nil
	})
	return m, err
}

func (m *memorome) call(name string, args map[string]any) string {
	switch name {
	case "memorome_search":
		q, _ := args["query"].(string)
		return m.search(q)
	case "memorome_read":
		p, _ := args["path"].(string)
		if body, ok := m.pages[strings.TrimPrefix(p, "/")]; ok {
			return clip(body, 4000)
		}
		return "No page at " + p
	}
	return "unknown tool " + name
}

func (m *memorome) search(q string) string {
	words := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= 'à') })
	type hit struct {
		path  string
		score int
		at    int
	}
	var hits []hit
	for path, body := range m.pages {
		lower := strings.ToLower(body)
		score, at := 0, -1
		for _, w := range words {
			if len(w) < 4 {
				continue
			}
			if n := strings.Count(lower, w); n > 0 {
				score += n
				if at < 0 {
					at = strings.Index(lower, w)
				}
			}
		}
		if score > 0 {
			hits = append(hits, hit{path, score, at})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].score > hits[j].score || hits[i].score == hits[j].score && hits[i].path < hits[j].path
	})
	if len(hits) == 0 {
		return "No matching memories."
	}
	var b strings.Builder
	for i, h := range hits {
		if i == 3 {
			break
		}
		body := m.pages[h.path]
		start := max(0, h.at-200)
		fmt.Fprintf(&b, "%s:\n%s\n\n", h.path, clip(body[start:], 600))
	}
	return b.String()
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func readWAV(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) < 44 || string(raw[:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return nil, fmt.Errorf("%s: not a WAV file", path)
	}
	var rate uint32
	var channels, bits uint16
	for off := 12; off+8 <= len(raw); {
		id, size := string(raw[off:off+4]), int(binary.LittleEndian.Uint32(raw[off+4:off+8]))
		body := raw[off+8 : min(off+8+size, len(raw))]
		switch id {
		case "fmt ":
			channels, rate, bits = binary.LittleEndian.Uint16(body[2:4]), binary.LittleEndian.Uint32(body[4:8]), binary.LittleEndian.Uint16(body[14:16])
		case "data":
			if rate != inRate || channels != 1 || bits != 16 {
				return nil, fmt.Errorf("%s: %d Hz, %d channel(s), %d bit; want 16 kHz mono 16-bit", path, rate, channels, bits)
			}
			return body, nil
		}
		off += 8 + size + size%2
	}
	return nil, fmt.Errorf("%s: no data chunk", path)
}

func writeWAV(path string, pcm []byte, rate int) error {
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+len(pcm)))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16)} {
		_ = binary.Write(&b, binary.LittleEndian, v) // fmt chunk: size, PCM, mono, rate, byte rate, block align, bits
	}
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(pcm)))
	b.Write(pcm)
	return os.WriteFile(path, b.Bytes(), 0o644)
}

func summary(r *runReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s on %s, tools %s, voice %s, VAD silence %d ms, tool delay %d ms\n", r.Model, r.Location, r.Tools, r.Voice, r.SilenceM, r.ToolWait)
	for _, t := range r.Turns {
		fmt.Fprintf(&b, "\n%s (%.1f s): heard %q\n  first audio %d ms, reply audio %.1f s, last turn done %d ms, prompt %d / response %d tokens\n",
			t.Question, t.SpeechSec, strings.TrimSpace(t.HeardTranscript), t.FirstAudioMs, t.ReplyAudioSec, t.LastAudioEndMs, t.Usage.PromptTokens, t.Usage.ResponseTokens)
		for _, tool := range t.Tools {
			fmt.Fprintf(&b, "  tool %s %v: called %d ms, answered %d ms\n", tool.Name, tool.Args, tool.CalledMs, tool.AnsweredMs)
		}
		for _, sg := range t.Segments {
			fmt.Fprintf(&b, "  said %d–%d ms (%.1f s audio): %q\n", sg.StartMs, sg.EndMs, sg.AudioSec, strings.TrimSpace(sg.Transcript))
		}
		for _, n := range t.Notes {
			fmt.Fprintf(&b, "  note: %s\n", n)
		}
	}
	return b.String()
}
