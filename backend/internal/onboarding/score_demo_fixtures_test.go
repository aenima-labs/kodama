package onboarding

import "testing"

// demoProfile is onboarding/fixtures/<name>/profile.yaml: the scored target per
// dimension that l1_responses.yaml was expanded from. A demo presence's
// Persona Spec must come out of the engine at these levels.
type demoProfile struct {
	Hexaco map[string]float64 `yaml:"hexaco-pi-r"`
	PVQ    map[string]float64 `yaml:"pvq-rr"`
	MFQ    map[string]any     `yaml:"mfq-30"`
	ECRR   map[string]float64 `yaml:"ecr-r"`
	NFC    map[string]float64 `yaml:"nfc-18"`
}

func TestDemoFixturesScoreMatchProfile(t *testing.T) {
	def, err := Load(testDefinitionsRoot(t))
	if err != nil {
		t.Fatalf("load definitions: %v", err)
	}
	for _, name := range []string{"aina", "tapio"} {
		t.Run(name, func(t *testing.T) {
			checkDemoFixture(t, def, name)
		})
	}
}

func checkDemoFixture(t *testing.T, def *Definition, name string) {
	var fixture albertFixtureResponses
	loadYAMLFixture(t, testDefinitionsRoot(t)+"/fixtures/"+name+"/l1_responses.yaml", &fixture)
	var profile demoProfile
	loadYAMLFixture(t, testDefinitionsRoot(t)+"/fixtures/"+name+"/profile.yaml", &profile)

	facets, err := ScoreHEXACOFacets(def.Instruments["hexaco-pi-r"], fixture.Responses.HexacoPiR)
	if err != nil {
		t.Fatalf("hexaco: %v", err)
	}
	for facet, want := range profile.Hexaco {
		if got := facets[facet]; !almostEqual(got, want) {
			t.Errorf("hexaco %q: got %.2f want %.2f", facet, got, want)
		}
	}

	values, err := ScorePVQValues(def.Instruments["pvq-rr"], fixture.Responses.PvqRr)
	if err != nil {
		t.Fatalf("pvq: %v", err)
	}
	for value, want := range profile.PVQ {
		// Three items per value: a target can only be met to the nearest third.
		if got := values[value]; got < want-0.34 || got > want+0.34 {
			t.Errorf("pvq %q: got %.2f want %.2f", value, got, want)
		}
	}

	mfq, catchOK, err := ScoreMFQ(def.Instruments["mfq-30"], fixture.Responses.Mfq30.Relevance, fixture.Responses.Mfq30.Judgment)
	if err != nil {
		t.Fatalf("mfq: %v", err)
	}
	if !catchOK {
		t.Error("mfq catch items failed")
	}
	for foundation, raw := range profile.MFQ {
		want, ok := raw.(float64)
		if !ok {
			continue // CATCH answers, not a target
		}
		if got := mfq[foundation].Overall; got < want-0.17 || got > want+0.17 {
			t.Errorf("mfq %q: got %.2f want %.2f", foundation, got, want)
		}
	}

	anxiety, avoidance, err := ScoreECRR(def.Instruments["ecr-r"], fixture.Responses.EcrR)
	if err != nil {
		t.Fatalf("ecr-r: %v", err)
	}
	if !almostEqual(anxiety, profile.ECRR["anxiety"]) || !almostEqual(avoidance, profile.ECRR["avoidance"]) {
		t.Errorf("ecr-r: got anxiety %.2f avoidance %.2f, want %v", anxiety, avoidance, profile.ECRR)
	}

	nfc, err := ScoreNFC(def.Instruments["nfc-18"], fixture.Responses.Nfc18)
	if err != nil {
		t.Fatalf("nfc: %v", err)
	}
	if !almostEqual(nfc, profile.NFC["all"]) {
		t.Errorf("nfc: got %.2f want %.2f", nfc, profile.NFC["all"])
	}

	answers := map[string]string{}
	for id, r := range fixture.Responses.Crt2 {
		answers[id] = r.Answer
	}
	if got := ScoreCRTAnswers(def.Instruments["crt-2"], answers); got != 3 {
		t.Errorf("crt-2: got %d correct, want 3", got)
	}
}
