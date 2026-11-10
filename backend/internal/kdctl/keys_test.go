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
