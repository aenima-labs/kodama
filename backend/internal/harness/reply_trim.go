package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	adkagent "google.golang.org/adk/v2/agent"
	adkmodel "google.golang.org/adk/v2/model"
	adksession "google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// When the listener talks over a cascade reply on the voice track, the
// reply in the model's history is cut back to what they heard, so the next
// turn's model knows what was said rather than believing it said all of
// it. adk-python's CascadeLive does the same: its history holds a reply only
// as the listener heard it, whole words, the word in progress dropped
// (_cascade_live_connection.py, _record_spoken and _played_prefix). A reply
// they heard none of, because they spoke while it was prepared or before
// its first word played, is cut to the mark alone; CascadeLive records
// nothing for it, but the mark keeps the roles alternating.
//
// Kodama's runner has stored the whole reply by the time it is spoken, and
// ADK's session services only append. So the cut is recorded in the session
// state, by an event whose StateDelta names the reply's event, and a
// BeforeModelCallback puts the heard text in place of the reply in each
// later request. The stored event is never changed; any session backend
// keeps the record; a speculation's fork copies it with the events.

// cutMark ends a reply the listener talked over: a script's mark for speech
// cut off. A reply cut before its first word is the mark alone.
const cutMark = "—"

// heardStatePrefix keys the session state entries that record a cut reply.
// The rest of the key is the ID of the reply's event.
const heardStatePrefix = "kodama.heard."

// heardReply is one cut reply, as recorded in the session state.
type heardReply struct {
	// Text is the model text of the reply's event, which the next requests
	// carry as history unless it is replaced.
	Text string `json:"text"`
	// History replaces it: the words heard and cutMark.
	History string `json:"history"`
	// Drop, instead of History, removes the text and keeps the event's tool
	// calls: text said before a tool call in a reply nobody heard.
	Drop bool `json:"drop,omitempty"`
	// Nth is the event's place among the session's model events that have
	// text, from 0. It tells two replies with the same text apart.
	Nth    int    `json:"nth"`
	TurnID string `json:"turn_id,omitempty"`
}

// heardPrefix is the part of reply that the listener heard, given that they
// heard heardChars bytes of speech, sanitizeForSpeech(reply). It rounds down
// to the last word heard in full, as CascadeLive does: heard_chars is
// prorated by time within a chunk, and saying less than was heard costs a
// repeated word, while saying more has the model believe it told the
// listener something they never heard. whole is true when every word was
// heard; ok is false when speech could not be placed in reply.
func heardPrefix(reply, speech string, heardChars int) (prefix string, whole, ok bool) {
	if heardChars >= len(speech) {
		return reply, true, true
	}
	end := heardWordsEnd(speech, heardChars)
	if end == 0 {
		return "", false, true
	}
	pos, ok := alignSpeech(reply, speech, end)
	if !ok {
		return "", false, false
	}
	// The sanitizer drops markup that closes the last word heard: a bold's
	// "**", a link's "](url)". Keep it, up to the next space.
	for pos < len(reply) {
		r, n := utf8.DecodeRuneInString(reply[pos:])
		if unicode.IsSpace(r) {
			break
		}
		pos += n
	}
	prefix = strings.TrimRightFunc(reply[:pos], unicode.IsSpace)
	if prefix == strings.TrimRightFunc(reply, unicode.IsSpace) {
		return reply, true, true
	}
	return prefix, false, true
}

// heardWordsEnd is where the last word of speech that ends at or before n
// ends, or 0 when none does. Words are runs of non-space characters.
func heardWordsEnd(speech string, n int) int {
	end, start := 0, -1
	for i, r := range speech {
		switch {
		case !unicode.IsSpace(r):
			if start < 0 {
				start = i
			}
		case start >= 0:
			if i > n {
				return end
			}
			end, start = i, -1
		}
	}
	if start >= 0 && len(speech) <= n {
		end = len(speech)
	}
	return end
}

// alignSpeech is the position in reply just after the first end bytes of
// speech, sanitizeForSpeech(reply). The sanitizer deletes markup and a
// link's URL, turns "…" into "...", and collapses whitespace. With "…"
// written as "..." here too (both 3 bytes, so offsets hold), speech is a
// subsequence of the reply, whitespace aside, and a greedy match finds it.
// Where deleted text happens to match, the greedy match lands early, never
// late; URLs hold no spaces, so it lands in the right word.
func alignSpeech(reply, speech string, end int) (int, bool) {
	reply = strings.ReplaceAll(reply, "…", "...")
	i, j := 0, 0
	for i < end && j < len(reply) {
		sr, sn := utf8.DecodeRuneInString(speech[i:])
		rr, rn := utf8.DecodeRuneInString(reply[j:])
		if sr == rr || (unicode.IsSpace(sr) && unicode.IsSpace(rr)) {
			i += sn
		}
		j += rn
	}
	return j, i >= end
}

// markCut ends the words heard with cutMark. A trailing comma or dash goes;
// after a full stop the mark stands apart.
func markCut(prefix string) string {
	p := strings.TrimRightFunc(prefix, unicode.IsSpace)
	p = strings.TrimRight(p, ",;:-–—")
	p = strings.TrimRightFunc(p, unicode.IsSpace)
	if p == "" {
		return cutMark
	}
	if last, _ := utf8.DecodeLastRuneInString(p); strings.ContainsRune(".!?…", last) {
		return p + " " + cutMark
	}
	return p + cutMark
}

// modelText is the text a content says, its thoughts left out.
func modelText(c *genai.Content) string {
	if c == nil {
		return ""
	}
	var b strings.Builder
	for _, p := range c.Parts {
		if p != nil && p.Text != "" && !p.Thought && p.FunctionCall == nil && p.FunctionResponse == nil {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func isModelRole(role string) bool { return role == genai.RoleModel || role == "model" }

// StoreHeardReply records that the listener heard only part of the last
// reply in an ADK session: later requests carry history in its place. spoken
// is the reply that was spoken, to check the last model text is that reply;
// when it is not, nothing is recorded and stored is false.
func (h *SessionHandler) StoreHeardReply(ctx context.Context, role, sessionID, spoken, history, turnID string) (stored bool, err error) {
	sess, author, err := h.heardSession(ctx, role, sessionID)
	if err != nil || sess == nil {
		return false, err
	}
	var target *adksession.Event
	nth := -1
	for ev, i := range modelTextEvents(sess) {
		target, nth = ev, i
	}
	if target == nil || target.ID == "" {
		return false, nil
	}
	text := modelText(target.Content)
	if strings.TrimSpace(text) != strings.TrimSpace(spoken) {
		return false, nil
	}
	return h.appendHeard(ctx, sess, author, map[string]heardReply{
		target.ID: {Text: text, History: history, Nth: nth, TurnID: turnID},
	})
}

// StoreUnheardReply records that the listener heard none of the reply ADK
// invocation produced: later requests carry cutMark in place of its last
// text, and none of its earlier text (said before a tool call), its tool
// calls staying. The invocation, not the text, finds the reply: the run may
// have stopped before its last text, and the gates may have changed it.
// stored is false when the invocation left no model text in the session, as
// when the run was cancelled before the model answered.
func (h *SessionHandler) StoreUnheardReply(ctx context.Context, role, sessionID, invocationID, turnID string) (stored bool, err error) {
	if invocationID == "" {
		return false, nil
	}
	sess, author, err := h.heardSession(ctx, role, sessionID)
	if err != nil || sess == nil {
		return false, err
	}
	recs := map[string]heardReply{}
	last := ""
	for ev, nth := range modelTextEvents(sess) {
		if ev.InvocationID != invocationID || ev.ID == "" {
			continue
		}
		recs[ev.ID] = heardReply{Text: modelText(ev.Content), Drop: true, Nth: nth, TurnID: turnID}
		last = ev.ID
	}
	if last == "" {
		return false, nil
	}
	rec := recs[last]
	rec.Drop, rec.History = false, cutMark
	recs[last] = rec
	return h.appendHeard(ctx, sess, author, recs)
}

// heardSession is the ADK session a cut reply is recorded in, and the author
// of the record. Nil when there is none.
func (h *SessionHandler) heardSession(ctx context.Context, role, sessionID string) (adksession.Session, string, error) {
	if h == nil || h.sessionSvc == nil || sessionID == "" {
		return nil, "", nil
	}
	author := "kodama-friend"
	if role == "donor" {
		author = "kodama-interviewer"
	}
	resp, err := h.sessionSvc.Get(ctx, &adksession.GetRequest{AppName: adkAppForRole(role), UserID: "recipient", SessionID: sessionID})
	if err != nil {
		return nil, "", fmt.Errorf("heard reply: %w", err)
	}
	if resp == nil || resp.Session == nil || resp.Session.Events() == nil {
		return nil, "", nil
	}
	return resp.Session, author, nil
}

// modelTextEvents yields a session's model events that have text, each with
// its place among them, from 0.
func modelTextEvents(sess adksession.Session) iter.Seq2[*adksession.Event, int] {
	return func(yield func(*adksession.Event, int) bool) {
		nth := -1
		for ev := range sess.Events().All() {
			if ev == nil || ev.Content == nil || !isModelRole(ev.Content.Role) || modelText(ev.Content) == "" {
				continue
			}
			nth++
			if !yield(ev, nth) {
				return
			}
		}
	}
}

// appendHeard records cut replies, keyed by their events' IDs, in one event.
func (h *SessionHandler) appendHeard(ctx context.Context, sess adksession.Session, author string, recs map[string]heardReply) (bool, error) {
	ev := adksession.NewEvent(ctx, "reply-cut-"+uuid.NewString())
	ev.Author = author
	for id, rec := range recs {
		ev.Actions.StateDelta[heardStatePrefix+id] = rec
	}
	if err := h.sessionSvc.AppendEvent(ctx, sess, ev); err != nil {
		return false, fmt.Errorf("heard reply: %w", err)
	}
	return true, nil
}

// heardRepliesBeforeModel is the BeforeModelCallback that puts each cut
// reply's heard text in place of the reply in the request's history.
func heardRepliesBeforeModel() func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
	return func(ctx adkagent.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
		if ctx == nil || req == nil {
			return nil, nil
		}
		applyHeardReplies(req, heardRepliesIn(ctx.ReadonlyState()))
		return nil, nil
	}
}

// heardRepliesIn reads the cut replies recorded in a session state.
func heardRepliesIn(state adksession.ReadonlyState) []heardReply {
	if state == nil {
		return nil
	}
	var out []heardReply
	for key, v := range state.All() {
		if !strings.HasPrefix(key, heardStatePrefix) {
			continue
		}
		rec, ok := v.(heardReply)
		if !ok {
			// A backend that stores state as JSON gives back a map.
			b, err := json.Marshal(v)
			if err != nil || json.Unmarshal(b, &rec) != nil {
				continue
			}
		}
		if rec.Text != "" && (rec.History != "" || rec.Drop) {
			out = append(out, rec)
		}
	}
	return out
}

// applyHeardReplies replaces each recorded reply in req's contents with its
// heard text. A record matches a model content with the same text, the one
// at its place among model texts if there are several; one it cannot place
// is left alone. Contents are replaced, not changed: they may be shared.
func applyHeardReplies(req *adkmodel.LLMRequest, recs []heardReply) int {
	if req == nil || len(recs) == 0 {
		return 0
	}
	type candidate struct{ idx, nth int }
	byText := map[string][]candidate{}
	nth := -1
	for i, c := range req.Contents {
		if c == nil || !isModelRole(c.Role) {
			continue
		}
		text := modelText(c)
		if text == "" {
			continue
		}
		nth++
		byText[text] = append(byText[text], candidate{i, nth})
	}
	replaced := 0
	for _, rec := range recs {
		matches := byText[rec.Text]
		idx := -1
		for _, c := range matches {
			if c.nth == rec.Nth {
				idx = c.idx
			}
		}
		if idx < 0 && len(matches) == 1 {
			idx = matches[0].idx
		}
		if idx < 0 {
			continue
		}
		if rec.Drop {
			req.Contents[idx] = withModelText(req.Contents[idx], "")
		} else {
			req.Contents[idx] = withModelText(req.Contents[idx], rec.History)
		}
		replaced++
	}
	return replaced
}

// withModelText is a copy of c whose text is text: the first text part
// carries it, later ones go, and tool calls and thoughts stay. An empty text
// removes every text part; a content left with no parts gets cutMark, as an
// empty one is not a valid turn.
func withModelText(c *genai.Content, text string) *genai.Content {
	out := &genai.Content{Role: c.Role, Parts: make([]*genai.Part, 0, len(c.Parts))}
	placed := text == ""
	for _, p := range c.Parts {
		if p == nil {
			continue
		}
		if p.Text != "" && !p.Thought && p.FunctionCall == nil && p.FunctionResponse == nil {
			if placed {
				continue
			}
			placed = true
			cp := *p
			cp.Text = text
			out.Parts = append(out.Parts, &cp)
			continue
		}
		out.Parts = append(out.Parts, p)
	}
	if len(out.Parts) == 0 {
		out.Parts = []*genai.Part{genai.NewPartFromText(cutMark)}
	}
	return out
}

// trimToHeard cuts a reply the listener talked over back to what they heard,
// wherever the session keeps it for later turns: the model's history (ADK
// session adkKey), the recall tail, and the last exchange the gates read.
// reply is the reply as stored and spoken, speech its sanitizeForSpeech,
// invocation the ADK invocation that produced it (TurnOutcome.InvocationID).
// A reply heard in part is found in the history by its text; one heard not
// at all by its invocation, so a run stopped before its last text is cut
// too. The cut gets the history text, for the turn record; the turn
// document and the conversation transcript keep the whole reply.
func (vs *VoiceSession) trimToHeard(ctx context.Context, adkKey, invocation, reply, speech string, cut *ReplyCut) {
	if vs == nil || cut == nil {
		return
	}
	if cut.SpeechChars == 0 {
		cut.SpeechChars = len(speech)
	}
	heard := ""
	if cut.HeardChars > 0 {
		var whole, ok bool
		heard, whole, ok = heardPrefix(reply, speech, cut.HeardChars)
		if !ok {
			slog.Warn("reply.trim: spoken text not found in the reply — history keeps all of it",
				"session", vs.sessionID, "turn_id", cut.TurnID, "heard_chars", cut.HeardChars)
			return
		}
		if whole {
			return
		}
	}
	history := markCut(heard)
	stored := false
	if h := vs.deps.Handler; h != nil {
		var err error
		switch {
		case heard == "" && invocation != "":
			stored, err = h.StoreUnheardReply(ctx, vs.role, adkKey, invocation, cut.TurnID)
		case strings.TrimSpace(reply) != "":
			stored, err = h.StoreHeardReply(ctx, vs.role, adkKey, reply, history, cut.TurnID)
		}
		if err != nil {
			slog.Warn("reply.trim: history not trimmed", "session", vs.sessionID, "turn_id", cut.TurnID, "err", err)
		}
	}
	if strings.TrimSpace(reply) == "" && !stored {
		return
	}
	cut.History = history
	vs.recall.replaceReply(reply, heard)
	vs.mu.Lock()
	if vs.lastExchange.Reply == reply {
		vs.lastExchange.Reply = history
	}
	vs.mu.Unlock()
	slog.Info("reply.trim", "session", vs.sessionID, "turn_id", cut.TurnID, "reason", cut.Reason,
		"heard_chars", cut.HeardChars, "speech_chars", cut.SpeechChars,
		"reply_chars", len(reply), "kept_chars", len(heard), "history_stored", stored)
}
