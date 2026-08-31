package audio

// Utterance is one flushed speech segment ready for STT.
// Reason is a VAD / PTT flush cause such as "end_silence", "max_length",
// or "ptt_end".
type Utterance struct {
	WAV    []byte
	Reason string
}

// ExplicitEnd reports whether the speaker closed the turn themselves
// (push-to-talk / tap-to-talk) rather than energy VAD inferring it.
func (u Utterance) ExplicitEnd() bool {
	return u.Reason == "ptt_end"
}
