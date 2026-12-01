package onboarding

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newRealEngine(t *testing.T) (*Engine, *fakeVisitStore) {
	t.Helper()
	def := loadRealDefinition(t)
	if err := Validate(def); err != nil {
		t.Fatalf("validate: %v", err)
	}
	visits := newFakeVisitStore()
	eng := NewEngine(def, newFakeStateStore(), newFakeStackStore(), newFakeFactStore(), visits, newFakeResponseStore())
	return eng, visits
}

func TestLoadPresenceFixture_DemoAino(t *testing.T) {
	pf, responses, err := LoadPresenceFixture(testDefinitionsRoot(t), "demo", "donor-aina")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if pf.DisplayName == "" || pf.Facts["preferred_name"] == "" {
		t.Fatalf("fixture missing persona values: %+v", pf)
	}
	// Recall reads ages ("in her twenties") from it.
	if pf.Facts["birth_year"] != "1953" {
		t.Fatalf("birth_year = %q, want 1953", pf.Facts["birth_year"])
	}
	if pf.Facts["consent.data_donorship"] != "true" {
		t.Fatalf("YAML bool should load as \"true\", got %q", pf.Facts["consent.data_donorship"])
	}
	if len(responses["hexaco-pi-r"]) != 100 || len(responses["mfq-30"]) != 32 || responses["crt-2"]["1"] != "second place" {
		t.Fatalf("responses not flattened: hexaco=%d mfq=%d crt=%v", len(responses["hexaco-pi-r"]), len(responses["mfq-30"]), responses["crt-2"])
	}
}

// The Slush presence is an alias of Aina's entry, so it carries her persona.
func TestLoadPresenceFixture_SlushAinaIsAina(t *testing.T) {
	root := testDefinitionsRoot(t)
	aina, ainaResponses, err := LoadPresenceFixture(root, "demo", "donor-aina")
	if err != nil {
		t.Fatal(err)
	}
	slush, slushResponses, err := LoadPresenceFixture(root, "demo", "slush-aina")
	if err != nil {
		t.Fatalf("load slush-aina: %v", err)
	}
	if slush.DisplayName != aina.DisplayName || slush.Status != aina.Status || slush.Facts["preferred_name"] != aina.Facts["preferred_name"] {
		t.Fatalf("slush-aina = %+v, want Aina's entry %+v", slush, aina)
	}
	if len(slushResponses["hexaco-pi-r"]) != len(ainaResponses["hexaco-pi-r"]) {
		t.Fatal("slush-aina did not load Aina's L1 answers")
	}
}

func TestLoadPresenceFixture_Unknown(t *testing.T) {
	root := testDefinitionsRoot(t)
	for _, tc := range []struct{ set, slug string }{
		{"demo", "donor-nobody"},
		{"no-such-set", "donor-aina"},
		{"../onboarding", "donor-aina"},
	} {
		if _, _, err := LoadPresenceFixture(root, tc.set, tc.slug); !errors.Is(err, ErrNoFixture) {
			t.Errorf("%s/%s: err = %v, want ErrNoFixture", tc.set, tc.slug, err)
		}
	}
}

// The demo fixture completes the real graph from nothing, and again from a
// state a live demo left behind: onboarding restarted, the donor's own name
// recorded, a journey stopped at the name step.
func TestApplyCompleted_DemoFixture(t *testing.T) {
	ctx := context.Background()
	pf, responses, err := LoadPresenceFixture(testDefinitionsRoot(t), "demo", "donor-aina")
	if err != nil {
		t.Fatal(err)
	}

	for _, corrupt := range []bool{false, true} {
		eng, visits := newRealEngine(t)
		memRoot := t.TempDir()
		eng.SetIdentityHooks(IdentityHooks{
			MemoromeRoot: memRoot,
			ResolveSlug:  func(context.Context, string) (string, error) { return "donor-aina", nil },
		})
		const pid = "p-aina"
		if corrupt {
			if err := eng.Start(ctx, pid, "s1"); err != nil {
				t.Fatal(err)
			}
			if _, err := eng.CompleteNode(ctx, pid, "s1", "greet"); err != nil {
				t.Fatal(err)
			}
			if err := eng.RecordFacts(ctx, pid, "s1", "form", map[string]string{"preferred_name": "Anton"}); err != nil {
				t.Fatal(err)
			}
			st, _ := eng.Status(ctx, pid)
			if st.Complete {
				t.Fatal("setup: onboarding should be in progress")
			}
		}

		if err := eng.ApplyCompleted(ctx, pid, "fixture:demo", pf.Facts, responses); err != nil {
			t.Fatalf("corrupt=%v: apply: %v", corrupt, err)
		}
		st, err := eng.Status(ctx, pid)
		if err != nil {
			t.Fatal(err)
		}
		if !st.Complete {
			t.Fatalf("corrupt=%v: status not complete: section=%s node=%s", corrupt, st.Section, st.NodeID)
		}
		facts, _ := eng.Facts(ctx, pid)
		if facts["preferred_name"] != pf.Facts["preferred_name"] {
			t.Fatalf("preferred_name = %q", facts["preferred_name"])
		}
		for _, k := range []string{"intro.complete", "questionnaire.complete", "instrument.hexaco-pi-r.complete", "interview.readiness_signal"} {
			if facts[k] != "true" {
				t.Errorf("corrupt=%v: %s = %q, want true", corrupt, k, facts[k])
			}
		}
		if facts["onboarding.declined"] != "" {
			t.Errorf("onboarding.declined must stay unset, got %q", facts["onboarding.declined"])
		}
		for _, task := range st.Tasks {
			want := TaskDone
			if task.ID == "consent_declined" {
				want = TaskLocked
			}
			if task.State != want {
				t.Errorf("task %s state %s, want %s", task.ID, task.State, want)
			}
		}
		for _, v := range visits.visits {
			if v.open {
				t.Errorf("corrupt=%v: visit to %s left open", corrupt, v.nodeID)
			}
		}
		ident, err := os.ReadFile(filepath.Join(memRoot, "donor-aina", "compiled", "voice", "identity.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(ident), "preferred_name: "+pf.Facts["preferred_name"]) || strings.Contains(string(ident), "Anton") {
			t.Fatalf("identity.md:\n%s", ident)
		}
		// Starting a donor session afterwards must not reopen onboarding.
		if err := eng.Start(ctx, pid, "s2"); err != nil {
			t.Fatal(err)
		}
		if _, _, ok, _ := eng.Frontier(ctx, pid); ok {
			t.Fatal("frontier reopened after Start")
		}
	}
}

func TestApplyCompleted_MissingConsentFails(t *testing.T) {
	eng, _ := newRealEngine(t)
	err := eng.ApplyCompleted(context.Background(), "p", "fixture:test", Facts{"preferred_name": "X", "interest.use_cases": "satisfied"}, nil)
	if err == nil || !strings.Contains(err.Error(), "explain_data_and_consent") {
		t.Fatalf("err = %v, want it to name the consent step", err)
	}
}

func TestReviseFacts_AfterComplete(t *testing.T) {
	ctx := context.Background()
	pf, responses, err := LoadPresenceFixture(testDefinitionsRoot(t), "demo", "donor-aina")
	if err != nil {
		t.Fatal(err)
	}
	eng, _ := newRealEngine(t)
	if err := eng.ApplyCompleted(ctx, "p", "fixture:demo", pf.Facts, responses); err != nil {
		t.Fatal(err)
	}
	ask, err := eng.AskFor(ctx, "p", "setup_safety_contact")
	if err != nil {
		t.Fatal(err)
	}
	if len(ask.Fields) != 3 || ask.Fields[2].Value != pf.Facts["home_location"] {
		t.Fatalf("ask = %+v", ask)
	}
	if err := eng.ReviseFacts(ctx, "p", "", "setup_safety_contact", "form", map[string]string{"home_location": "Helsinki"}); err != nil {
		t.Fatal(err)
	}
	facts, _ := eng.Facts(ctx, "p")
	if facts["home_location"] != "Helsinki" {
		t.Fatalf("home_location = %q", facts["home_location"])
	}
	if st, _ := eng.Status(ctx, "p"); !st.Complete {
		t.Fatal("revising an answer reopened onboarding")
	}
	if err := eng.ReviseFacts(ctx, "p", "", "setup_safety_contact", "form", map[string]string{"preferred_name": "Y"}); err == nil {
		t.Fatal("a key from another step should be rejected")
	}
	if _, err := eng.AskFor(ctx, "p", "greet"); err == nil {
		t.Fatal("a say step has nothing to revise")
	}
}
