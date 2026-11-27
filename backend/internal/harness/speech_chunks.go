package harness

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"
)

// Chunk sizes for speaking a reply clip by clip (VoiceConfig.ChunkedTTS).
// The first chunk is short so its synthesis returns quickly and the client
// starts playing; each later chunk is synthesized while the one before it
// plays, so it can be longer — fewer requests, smoother prosody.
const (
	firstSpeechChunkMin = 40
	firstSpeechChunkMax = 160
	laterSpeechChunkMax = 320
)

// speechAbbreviations end with a period that does not end a sentence.
var speechAbbreviations = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "dr": true, "prof": true, "st": true,
	"jr": true, "sr": true, "vs": true, "etc": true, "e.g": true, "i.e": true,
	"no": true, "approx": true, "mt": true, "ft": true,
}

// splitSpeech cuts sanitized reply text into chunks for clip-by-clip TTS.
// Chunks end on sentence boundaries. The first chunk is at least
// firstSpeechChunkMin characters when the text allows, so a reply opening
// "Yes." is not synthesized as a lone word; a first sentence longer than
// firstSpeechChunkMax is cut at a clause boundary instead. Joining the
// chunks with a space gives back the text, modulo whitespace.
func splitSpeech(text string) []string {
	sentences := speechSentences(text)
	if len(sentences) == 0 {
		return nil
	}
	var chunks []string
	var cur strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			chunks = append(chunks, s)
		}
		cur.Reset()
	}
	for _, s := range sentences {
		if len(chunks) == 0 {
			if cur.Len() == 0 && len(s) > firstSpeechChunkMax {
				head, tail := splitClause(s, firstSpeechChunkMax)
				if tail != "" {
					chunks = append(chunks, head)
					s = tail
				}
			} else if cur.Len() > 0 && cur.Len()+1+len(s) > firstSpeechChunkMax {
				flush()
			}
			if len(chunks) == 0 {
				appendSentence(&cur, s)
				if cur.Len() >= firstSpeechChunkMin {
					flush()
				}
				continue
			}
		}
		if cur.Len() > 0 && cur.Len()+1+len(s) > laterSpeechChunkMax {
			flush()
		}
		appendSentence(&cur, s)
	}
	flush()
	return chunks
}

func appendSentence(b *strings.Builder, s string) {
	if b.Len() > 0 {
		b.WriteByte(' ')
	}
	b.WriteString(s)
}

// speechSentences splits on . ! ? … (plus any closing quotes or brackets)
// followed by whitespace, and on line breaks. A period after a known
// abbreviation or a single-letter initial does not end a sentence.
func speechSentences(text string) []string {
	var out []string
	emit := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		runes := []rune(line)
		start := 0
		for i := 0; i < len(runes); i++ {
			r := runes[i]
			if r != '.' && r != '!' && r != '?' && r != '…' {
				continue
			}
			end := i + 1
			for end < len(runes) && strings.ContainsRune(".!?…\"'”’)]", runes[end]) {
				end++
			}
			if end < len(runes) && !unicode.IsSpace(runes[end]) {
				i = end - 1
				continue
			}
			if r == '.' && end == i+1 && periodIsAbbreviation(runes[start:i]) {
				continue
			}
			emit(string(runes[start:end]))
			start = end
			i = end - 1
		}
		emit(string(runes[start:]))
	}
	return out
}

// periodIsAbbreviation reports whether the word right before a period is an
// abbreviation or a single-letter initial ("J. R. R. Tolkien").
func periodIsAbbreviation(before []rune) bool {
	j := len(before)
	for j > 0 && !unicode.IsSpace(before[j-1]) {
		j--
	}
	word := strings.ToLower(strings.TrimLeft(string(before[j:]), "\"'“‘(["))
	if word == "" {
		return false
	}
	if len([]rune(word)) == 1 && unicode.IsLetter([]rune(word)[0]) {
		return true
	}
	return speechAbbreviations[word]
}

// splitClause cuts a long sentence at the last clause break (", " "; "
// ": " " — ") at or before limit, falling back to the last space. tail is ""
// when there is no sensible place to cut.
func splitClause(s string, limit int) (head, tail string) {
	if len(s) <= limit {
		return s, ""
	}
	window := s[:limit]
	cut := -1
	for _, sep := range []string{", ", "; ", ": ", " — ", " – "} {
		i := strings.LastIndex(window, sep)
		if i < 0 {
			continue
		}
		if c := i + len(strings.TrimRight(sep, " ")); c > cut {
			cut = c
		}
	}
	if cut < firstSpeechChunkMin {
		if i := strings.LastIndex(window, " "); i >= firstSpeechChunkMin {
			cut = i
		}
	}
	if cut < firstSpeechChunkMin {
		return s, ""
	}
	return strings.TrimSpace(s[:cut]), strings.TrimSpace(s[cut:])
}

// synthesizedChunk is one reply chunk's audio, in reply order.
type synthesizedChunk struct {
	index int
	text  string
	audio []byte
	err   error
	took  time.Duration
}

// speakReply speaks sanitized reply text through sp. With a queueing client
// and ChunkedTTS on, the text is split by splitSpeech and chunk n+1 is
// synthesized while chunk n is sent and played; otherwise it is one clip.
// It returns the time the first clip was handed to the client (zero when
// nothing was spoken). An error means the first chunk could not be
// synthesized: nothing was spoken. A later chunk's failure ends the reply
// early with a notice and no error, since the client is already speaking.
func (vs *VoiceSession) speakReply(ctx context.Context, sp *turnSpeaker, speechText string) (time.Time, error) {
	chunks := []string{speechText}
	if sp.queue && vs.deps.Voice.ChunkedTTS {
		if split := splitSpeech(speechText); len(split) > 0 {
			chunks = split
		}
	}
	synthCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// One chunk of lookahead: the producer synthesizes the next chunk while
	// the consumer below sends the current one and the client plays it.
	results := make(chan synthesizedChunk, 1)
	go func() {
		defer close(results)
		for i, text := range chunks {
			start := time.Now()
			clip, err := vs.synthesize(synthCtx, text)
			select {
			case results <- synthesizedChunk{index: i, text: text, audio: clip, err: err, took: time.Since(start)}:
			case <-synthCtx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	// Where each chunk starts in speechText, for the playback cursor.
	at := make([]int, len(chunks))
	for i, pos := 0, 0; i < len(chunks); i++ {
		if j := strings.Index(speechText[pos:], chunks[i]); j >= 0 {
			pos += j
		}
		at[i] = pos
		pos = min(pos+len(chunks[i]), len(speechText))
	}
	defer sp.endSpeech()

	var first time.Time
	for r := range results {
		if r.err != nil {
			if r.index == 0 {
				return time.Time{}, r.err
			}
			slog.Warn("tts chunk failed — ending reply early",
				"session", vs.sessionID, "chunk", r.index, "of", len(chunks), "err", r.err)
			vs.publishAgentNotice(shortAgentError(fmt.Sprintf("TTS failed on part %d of the reply", r.index+1), r.err))
			return first, nil
		}
		if !sp.speak(speechClip{
			audio: r.audio, label: fmt.Sprintf("reply-%d", r.index), reply: true,
			chunk: r.index, text: r.text, textAt: at[r.index], textOf: len(speechText),
		}) {
			return first, nil
		}
		if r.index == 0 {
			first = time.Now()
		}
		slog.Debug("tts chunk sent", "session", vs.sessionID,
			"chunk", r.index, "of", len(chunks), "chars", len(r.text), "tts_ms", r.took.Milliseconds())
	}
	return first, nil
}
