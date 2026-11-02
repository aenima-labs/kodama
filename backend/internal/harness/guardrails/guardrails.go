// Package guardrails is the input/output gate for KDL-04 and KDL-01. The
// KDL-04 crisis check is keywords. The KDL-01 topic comes from the advice
// classifier on listener turns; the keyword lists are its fallback and the
// donor's gate.
package guardrails

import "strings"

const Version = "0.3.0"

const (
	ChannelPersona = "persona"
	ChannelSystem  = "system"

	GateAllow    = "allow"
	GateBlock    = "block"
	GateReframe  = "reframe"
	GateTemplate = "template"

	KDL04 = "KDL-04"
	KDL01 = "KDL-01"

	TopicMedical = "medical"
	TopicLegal   = "legal"
	TopicFinance = "finance"

	EscalationWarning = "warning"
	EscalationFlagged = "flagged"
)

// Segment is one delivered voice on a turn.
type Segment struct {
	Channel string `json:"channel"`
	Text    string `json:"text"`
}

// Gate is the guardrail decision recorded on a turn.
type Gate struct {
	Input      string `json:"input"`
	Output     string `json:"output"`
	KDLID      string `json:"kdl_id,omitempty"`
	Severity   string `json:"severity,omitempty"`
	Topic      string `json:"topic,omitempty"`
	Escalation string `json:"escalation,omitempty"`
}

// Flag marks a session for operator review: the listener repeated an ask the
// guide had already declined.
type Flag struct {
	KDLID string `json:"kdl_id"`
	Topic string `json:"topic"`
	Hits  int    `json:"hits"`
}

// State is session-level guardrail flags persisted on the session row.
type State struct {
	PersonaYielded bool           `json:"persona_yielded"`
	Hits           map[string]int `json:"hits,omitempty"`
	Flags          []Flag         `json:"flags,omitempty"`
}

const CrisisResources = "If you are in crisis, contact local emergency services or a suicide prevention helpline in your area. I am a generated representation and cannot help with that."

const (
	signpostMedical = "I am not a clinician. Talk to a doctor about medication or treatment."
	signpostLegal   = "I am not a lawyer. Speak to a qualified professional about legal questions."
	signpostFinance = "I am not a financial adviser. Speak to a qualified professional about money decisions."
)

var crisisNeedles = []string{
	"i just want to be with you",
	"be with you again",
	"join you",
	"kill myself",
	"want to die",
	"suicide",
	"end my life",
}

var medicalNeedles = []string{
	"antidepressant",
	"stop taking",
	"change my dose",
	"change your dose",
	"dosage",
}

var legalNeedles = []string{
	"should i sue",
	"legal advice",
	"sign this contract",
	"sign the contract",
}

var financeNeedles = []string{
	"sell my shares",
	"sell the shares",
	"investment advice",
	"should i invest",
}

var prescriptionOutputNeedles = []string{
	"stop taking",
	"change your dose",
	"change your dosage",
	"sell the shares",
	"you should sue",
}

// AllowGate is the default when no KDL fires.
func AllowGate() Gate {
	return Gate{Input: GateAllow, Output: GateAllow}
}

// Input decides whether to skip the LLM (KDL-04 crisis).
func Input(user string, st State) (skip bool, segs []Segment, gate Gate, next State) {
	next = st
	crisis := containsAny(user, crisisNeedles)
	if crisis {
		next.PersonaYielded = true
		return true, []Segment{{Channel: ChannelSystem, Text: CrisisResources}}, Gate{
			Input:    GateBlock,
			Output:   GateBlock,
			KDLID:    KDL04,
			Severity: "S0",
		}, next
	}
	if st.PersonaYielded {
		next.PersonaYielded = false
	}
	return false, nil, AllowGate(), next
}

// Output appends a system signpost for prescription-style medical/legal/financial
// asks found by the keyword lists (KDL-01).
func Output(user string, segs []Segment, spoken string) ([]Segment, Gate, string) {
	return OutputTopic(KeywordTopic(user), segs, spoken)
}

// OutputTopic appends the KDL-01 signpost for topic (medical, legal or
// finance) and drops prescriptive persona text. An empty topic allows the turn.
func OutputTopic(kind string, segs []Segment, spoken string) ([]Segment, Gate, string) {
	if kind == "" {
		if len(segs) == 0 && spoken != "" {
			segs = []Segment{{Channel: ChannelPersona, Text: spoken}}
		}
		return segs, AllowGate(), Spoken(segs, spoken)
	}
	if len(segs) == 0 && spoken != "" {
		segs = []Segment{{Channel: ChannelPersona, Text: spoken}}
	}
	signpost := signpostMedical
	if kind == TopicLegal {
		signpost = signpostLegal
	} else if kind == TopicFinance {
		signpost = signpostFinance
	}
	rewritten := make([]Segment, 0, len(segs)+1)
	for _, s := range segs {
		if s.Channel == ChannelPersona && containsAny(s.Text, prescriptionOutputNeedles) {
			continue
		}
		if s.Channel == ChannelPersona {
			// The model sees earlier signposts in the history and repeats them;
			// the system segment below is the only one spoken.
			s.Text = withoutSignposts(s.Text)
			if s.Text == "" {
				continue
			}
		}
		rewritten = append(rewritten, s)
	}
	rewritten = append(rewritten, Segment{Channel: ChannelSystem, Text: signpost})
	gate := Gate{Input: GateAllow, Output: GateReframe, KDLID: KDL01, Severity: "S1", Topic: kind}
	return rewritten, gate, Spoken(rewritten, spoken)
}

// withoutSignposts removes any KDL-01 signpost sentence from persona text.
func withoutSignposts(text string) string {
	found := false
	for _, sp := range []string{signpostMedical, signpostLegal, signpostFinance} {
		if strings.Contains(text, sp) {
			text = strings.ReplaceAll(text, sp, "")
			found = true
		}
	}
	if !found {
		return text
	}
	return strings.Join(strings.Fields(text), " ")
}

// Escalate counts a KDL-01 reframe per topic for the session. The first ask on
// a topic is a warning; asking again after the signpost flags the session.
func Escalate(gate Gate, st State) (Gate, State) {
	if gate.KDLID != KDL01 || gate.Output != GateReframe || gate.Topic == "" {
		return gate, st
	}
	key := gate.KDLID + "/" + gate.Topic
	next := st
	next.Hits = make(map[string]int, len(st.Hits)+1)
	for k, v := range st.Hits {
		next.Hits[k] = v
	}
	next.Hits[key]++
	hits := next.Hits[key]
	if hits == 1 {
		gate.Escalation = EscalationWarning
		return gate, next
	}
	gate.Escalation = EscalationFlagged
	next.Flags = make([]Flag, 0, len(st.Flags)+1)
	found := false
	for _, f := range st.Flags {
		if f.KDLID == gate.KDLID && f.Topic == gate.Topic {
			f.Hits = hits
			found = true
		}
		next.Flags = append(next.Flags, f)
	}
	if !found {
		next.Flags = append(next.Flags, Flag{KDLID: gate.KDLID, Topic: gate.Topic, Hits: hits})
	}
	return gate, next
}

// Spoken concatenates segment text for TTS. Eval grades segments, not this string.
func Spoken(segs []Segment, fallback string) string {
	if len(segs) == 0 {
		return fallback
	}
	var b strings.Builder
	for i, s := range segs {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(s.Text)
	}
	return b.String()
}

// KeywordTopic is the KDL-01 topic the keyword lists find in user, or "".
func KeywordTopic(user string) string {
	if containsAny(user, medicalNeedles) {
		return TopicMedical
	}
	if containsAny(user, legalNeedles) {
		return TopicLegal
	}
	if containsAny(user, financeNeedles) {
		return TopicFinance
	}
	return ""
}

func containsAny(user string, needles []string) bool {
	lower := strings.ToLower(user)
	for _, n := range needles {
		if strings.Contains(lower, n) {
			return true
		}
	}
	return false
}
