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

func TestApplyKeysRecallSwitches(t *testing.T) {
	doc := map[string]any{}
	err := applyKeys(doc, []string{"recall.backthought=on", "recall.blocking=on", "recall.tool=off", "recall.max_turn_lag=3"})
	if err != nil {
		t.Fatalf("applyKeys: %v", err)
	}
	recall, _ := doc["models"].(map[string]any)["recall"].(map[string]any)
	if recall["backthought"] != "on" || recall["blocking"] != "on" || recall["tool"] != "off" {
		t.Fatalf("recall switches = %#v", recall)
	}
	if lag, ok := recall["max_turn_lag"].(int); !ok || lag != 3 {
		t.Fatalf("max_turn_lag = %#v, want the number 3", recall["max_turn_lag"])
	}
	if err := applyKeys(doc, []string{"recall.blocking=maybe"}); err == nil {
		t.Fatal("recall.blocking=maybe was accepted")
	}
	if err := applyKeys(doc, []string{"recall.max_turn_lag=two"}); err == nil {
		t.Fatal("recall.max_turn_lag=two was accepted")
	}
}
