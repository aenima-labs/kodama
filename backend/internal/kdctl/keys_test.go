package kdctl

import "testing"

func TestApplyKeysListenerMemory(t *testing.T) {
	doc := map[string]any{}
	if err := applyKeys(doc, []string{"listener.memory=session"}); err != nil {
		t.Fatal(err)
	}
	models, _ := doc["models"].(map[string]any)
	if models["listener_memory"] != "session" {
		t.Fatalf("doc = %v, want models.listener_memory=session", doc)
	}
	if err := applyKeys(doc, []string{"listener.memory=forever"}); err == nil {
		t.Fatal("listener.memory=forever was accepted")
	}
}

func TestApplyKeysPinsPromptVersions(t *testing.T) {
	doc := map[string]any{"prompts": map[string]any{"friend": 2, "interviewer": 1}}
	if err := applyKeys(doc, []string{"prompts.friend=3"}); err != nil {
		t.Fatal(err)
	}
	pins := doc["prompts"].(map[string]any)
	if pins["friend"] != 3 || pins["interviewer"] != 1 {
		t.Fatalf("pins = %v", pins)
	}
	for _, bad := range []string{"prompts.friend=latest", "prompts.friend=0", "prompts.other=3"} {
		if err := applyKeys(doc, []string{bad}); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
}

func TestApplyKeysFillers(t *testing.T) {
	doc := map[string]any{}
	if err := applyKeys(doc, []string{"fillers=light", "fillers.after_ms=2200"}); err != nil {
		t.Fatal(err)
	}
	fillers, _ := doc["models"].(map[string]any)["fillers"].(map[string]any)
	if fillers["level"] != "light" || fillers["after_ms"] != 2200 {
		t.Fatalf("doc = %v, want models.fillers level=light after_ms=2200", doc)
	}
	for _, bad := range []string{"fillers=loud", "fillers.after_ms=0", "fillers.after_ms=60000"} {
		if err := applyKeys(doc, []string{bad}); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
}
