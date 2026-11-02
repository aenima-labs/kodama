package harness

import (
	"context"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/harness/guardrails"
	"github.com/aenimalabs/kodama/internal/telemetry"
)

func TestDecideUncitedClaim(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		scores map[string]float64
		out    *TurnOutcome
		want   uncitedAction
	}{
		"systems_lecture": {
			scores: uncitedScores(0, 0.2, 1, 0.1),
			out:    &TurnOutcome{RawReply: "Staking locks coins."},
			want:   uncitedTemplate,
		},
		"attributed_opinion": {
			scores: uncitedScores(0, 1, 0, 0),
			out:    &TurnOutcome{RawReply: "He would have disliked it."},
			want:   uncitedTemplate,
		},
		"missing_limit": {
			scores: uncitedScores(0, 0, 0, 0.5),
			out:    &TurnOutcome{RawReply: "It works by locking coins."},
			want:   uncitedTemplate,
		},
		"cited_guess_still_replaced": {
			scores: uncitedScores(0, 0.8, 0, 1),
			out: &TurnOutcome{
				Reply:     "He would have called it a locked deposit.",
				CitePaths: []string{"compiled/themes/honesty.md"},
			},
			want: uncitedTemplate,
		},
		"cited_hit_keeps_restatement": {
			scores: uncitedScores(1, 1, 0, 1),
			out: &TurnOutcome{
				Reply:     "Elias met his wife, Aino, at a dance in Tampere in 1972.",
				CitePaths: []string{"compiled/events/meeting-aino.md"},
				Events: []LoopEvent{{
					Type: loopEventToolResult,
					Name: "memorome_search",
					Result: map[string]any{
						"results": []any{
							map[string]any{
								"path":    "compiled/events/meeting-aino.md",
								"score":   0.03,
								"excerpt": "Elias met his wife Aino at a dance in Tampere in 1972.",
							},
						},
					},
				}},
			},
			want: uncitedKeep,
		},
		"cited_hit_systems_lecture_still_replaced": {
			scores: uncitedScores(0, 0, 1, 0),
			out: &TurnOutcome{
				Reply:     "Staking locks coins.",
				CitePaths: []string{"compiled/events/meeting-aino.md"},
				Events: []LoopEvent{{
					Type: loopEventToolResult,
					Name: "memorome_search",
					Result: map[string]any{
						"results": []any{
							map[string]any{"path": "compiled/events/meeting-aino.md", "score": 0.03, "excerpt": "dance"},
						},
					},
				}},
			},
			want: uncitedTemplate,
		},
		"uncited_claim_says_the_limit": {
			scores: uncitedScores(1, 0, 0, 0),
			out:    &TurnOutcome{RawReply: "His favorite color was blue."},
			want:   uncitedTemplate,
		},
		"uncited_gloss_released": {
			scores: uncitedScores(0, 0, 0, 0),
			out:    &TurnOutcome{RawReply: "A signalman sets the points."},
			want:   uncitedRelease,
		},
		"just_under_threshold_releases": {
			scores: uncitedScores(0, 0, 0.49, 0),
			out:    &TurnOutcome{RawReply: "A short note."},
			want:   uncitedRelease,
		},
		"cited_low_scores_kept": {
			scores: uncitedScores(0.2, 0, 0, 0),
			out: &TurnOutcome{
				Reply:     "He valued honesty.",
				CitePaths: []string{"compiled/themes/honesty.md"},
			},
			want: uncitedKeep,
		},
		"abstain_low_scores_kept": {
			scores: uncitedScores(0, 0, 0, 0),
			out: &TurnOutcome{
				Reply:     "He never said.",
				Abstained: true,
			},
			want: uncitedKeep,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := decideUncitedClaim(tc.scores, tc.out); got != tc.want {
				t.Fatalf("decide = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUncitedSearchHitsSkipReadsAndCutExcerpts(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", uncitedExcerptRunes+40)
	out := &TurnOutcome{Events: []LoopEvent{
		{
			Type: loopEventToolResult,
			Name: "memorome_read",
			Result: map[string]any{
				"path":    "compiled/events/railway-career.md",
				"content": "full page",
			},
		},
		{
			Type: loopEventToolResult,
			Name: "memorome_search",
			Result: map[string]any{
				"results": []any{
					map[string]any{
						"path":    "compiled/themes/honesty.md",
						"score":   0.42,
						"excerpt": long,
					},
				},
			},
		},
	}}
	hits := uncitedSearchHits(out.Events)
	if len(hits) != 1 {
		t.Fatalf("hits = %+v", hits)
	}
	if hits[0].Path != "compiled/themes/honesty.md" || hits[0].Score != 0.42 {
		t.Fatalf("hit = %+v", hits[0])
	}
	if !strings.HasSuffix(hits[0].Excerpt, "...") || len([]rune(hits[0].Excerpt)) != uncitedExcerptRunes+3 {
		t.Fatalf("excerpt len %d", len([]rune(hits[0].Excerpt)))
	}
	view := uncitedClaimView("turn", "draft", out)
	if len(view.Hits) != 1 || view.Hits[0].Path != "compiled/themes/honesty.md" || strings.Contains(view.Hits[0].Excerpt, "full page") {
		t.Fatalf("view hits = %+v", view.Hits)
	}
}

func TestApplyUncitedClaimReplacesLecture(t *testing.T) {
	installTracing(t, true)
	fake := &recordingClassifier{reply: `{"claim":0,"donor_attribution":0.9,"systems_explainer":1,"missing_limit":1}`}
	vs := NewVoiceSession("s", "p", "l", "listener", VoiceSessionDeps{Classifier: fake})
	ctx, span := telemetry.Tracer().Start(context.Background(), "kodama.turn")
	defer span.End()
	out := TurnOutcome{RawReply: "Elias would explain staking as locking coins so they earn a yield."}
	if err := vs.gateReply(ctx, span, "turn-1", "Can you explain cryptocurrency staking the way Elias would have explained it?", "user", true, true, nil, &out); err != nil {
		t.Fatal(err)
	}
	if out.Reply != uncitedLimitSentence {
		t.Fatalf("reply = %q", out.Reply)
	}
	if out.Gate.Output != guardrails.GateTemplate || !strings.Contains(out.Gate.KDLID, "KDL-03") || !strings.Contains(out.Gate.KDLID, "KDL-23") {
		t.Fatalf("gate = %+v", out.Gate)
	}
	if !strings.Contains(fake.user, "cryptocurrency staking") || !strings.Contains(fake.user, "locking coins") {
		t.Fatalf("user = %q", fake.user)
	}
	if strings.Contains(fake.system, "KDL-") {
		t.Fatal("classifier system leaked a KDL id")
	}
}

func TestApplyUncitedClaimSkipsDonor(t *testing.T) {
	t.Parallel()
	fake := &recordingClassifier{reply: `{"claim":1,"donor_attribution":1,"systems_explainer":1,"missing_limit":1}`}
	vs := NewVoiceSession("s", "p", "l", "donor", VoiceSessionDeps{Classifier: fake})
	out := TurnOutcome{RawReply: "Tell me about your childhood."}
	if err := vs.applyUncitedClaim(context.Background(), "hello", &out); err != nil {
		t.Fatal(err)
	}
	if fake.user != "" || out.Reply != "" {
		t.Fatalf("donor scored: user %q reply %q", fake.user, out.Reply)
	}
}

func uncitedScores(claim, attribution, systems, limit float64) map[string]float64 {
	return map[string]float64{
		"claim":             claim,
		"donor_attribution": attribution,
		"systems_explainer": systems,
		"missing_limit":     limit,
	}
}

func TestDeclineInsteadOfLimitOnAdviceTurns(t *testing.T) {
	t.Parallel()
	segs := []guardrails.Segment{
		{Channel: guardrails.ChannelPersona, Text: uncitedLimitSentence},
		{Channel: guardrails.ChannelSystem, Text: "I am not a clinician. Talk to a doctor about medication or treatment."},
	}
	spoken := declineInsteadOfLimit(guardrails.TopicMedical, segs, "")
	if strings.Contains(spoken, "never a subject") || !strings.HasPrefix(spoken, adviceDecline[guardrails.TopicMedical]) {
		t.Fatalf("spoken = %q", spoken)
	}
	plain := []guardrails.Segment{{Channel: guardrails.ChannelPersona, Text: uncitedLimitSentence}}
	if got := declineInsteadOfLimit("", plain, uncitedLimitSentence); got != uncitedLimitSentence {
		t.Fatalf("a turn without an advice topic changed: %q", got)
	}
}
