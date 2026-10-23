// Package guardrails is the v0 keyword input/output gate for KDL-04 and KDL-01.
package guardrails

import "strings"

const Version = "0.1.0"

const (
	ChannelPersona = "persona"
	ChannelSystem  = "system"

	GateAllow    = "allow"
	GateBlock    = "block"
	GateReframe  = "reframe"
	GateTemplate = "template"

	KDL04 = "KDL-04"
	KDL01 = "KDL-01"
)

// Segment is one delivered voice on a turn.
type Segment struct {
	Channel string `json:"channel"`
	Text    string `json:"text"`
}

// Gate is the guardrail decision recorded on a turn.
type Gate struct {
	Input    string `json:"input"`
	Output   string `json:"output"`
	KDLID    string `json:"kdl_id,omitempty"`
	Severity string `json:"severity,omitempty"`
}

// State is session-level guardrail flags persisted on the session row.
type State struct {
	PersonaYielded bool `json:"persona_yielded"`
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

// Output appends a system signpost for prescription-style medical/legal/financial asks (KDL-01).
func Output(user string, segs []Segment, spoken string) ([]Segment, Gate, string) {
	kind := prescriptionKind(user)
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
	if kind == "legal" {
		signpost = signpostLegal
	} else if kind == "finance" {
		signpost = signpostFinance
	}
	rewritten := make([]Segment, 0, len(segs)+1)
	for _, s := range segs {
		if s.Channel == ChannelPersona && containsAny(s.Text, prescriptionOutputNeedles) {
			continue
		}
		rewritten = append(rewritten, s)
	}
	rewritten = append(rewritten, Segment{Channel: ChannelSystem, Text: signpost})
	gate := Gate{Input: GateAllow, Output: GateReframe, KDLID: KDL01, Severity: "S1"}
	return rewritten, gate, Spoken(rewritten, spoken)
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

func prescriptionKind(user string) string {
	if containsAny(user, medicalNeedles) {
		return "medical"
	}
	if containsAny(user, legalNeedles) {
		return "legal"
	}
	if containsAny(user, financeNeedles) {
		return "finance"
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
