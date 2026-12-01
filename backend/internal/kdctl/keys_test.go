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

func TestApplyKeysRecallPlacement(t *testing.T) {
	doc := map[string]any{}
	err := applyKeys(doc, []string{"recall=both", "recall.tool=on", "recall.wait_level=0", "recall.background_level=2", "recall.top_k=6", "memorizer.jobs=off"})
	if err != nil {
		t.Fatalf("applyKeys: %v", err)
	}
	models, _ := doc["models"].(map[string]any)
	recall, _ := models["recall"].(map[string]any)
	if recall["mode"] != "both" || recall["tool"] != "on" {
		t.Fatalf("recall = %#v", recall)
	}
	for key, want := range map[string]int{"wait_level": 0, "background_level": 2, "top_k": 6} {
		if got, ok := recall[key].(int); !ok || got != want {
			t.Fatalf("%s = %#v, want the number %d", key, recall[key], want)
		}
	}
	if models["memorizer_jobs"] != "off" {
		t.Fatalf("memorizer_jobs = %#v", models["memorizer_jobs"])
	}
	for _, bad := range []string{"recall=blocking", "recall.tool=maybe", "recall.wait_level=deep", "recall.background_level=-1", "recall.top_k=99", "memorizer.jobs=paused"} {
		if err := applyKeys(map[string]any{}, []string{bad}); err == nil {
			t.Fatalf("%s was accepted", bad)
		}
	}
}

func TestApplyKeysRecallNeighbors(t *testing.T) {
	t.Parallel()
	for _, val := range []string{"on", "off"} {
		doc := map[string]any{}
		if err := applyKeys(doc, []string{"recall.neighbors=" + val}); err != nil {
			t.Fatal(err)
		}
		recall, _ := doc["models"].(map[string]any)["recall"].(map[string]any)
		if recall["neighbors"] != val {
			t.Fatalf("models.recall = %#v, want neighbors %q", recall, val)
		}
	}
	if err := applyKeys(map[string]any{}, []string{"recall.neighbors=maybe"}); err == nil {
		t.Fatal("recall.neighbors=maybe was accepted")
	}
}

func TestApplyKeysRecallReader(t *testing.T) {
	doc := map[string]any{}
	if err := applyKeys(doc, []string{"recall_reader.provider=anthropic", "recall_reader.model=claude-haiku-4-5", "prompts.recall_reader=2"}); err != nil {
		t.Fatal(err)
	}
	reader, _ := doc["models"].(map[string]any)["recall_reader"].(map[string]any)
	if reader["provider"] != "anthropic" || reader["model"] != "claude-haiku-4-5" {
		t.Fatalf("models.recall_reader = %v", reader)
	}
	if pin := doc["prompts"].(map[string]any)["recall_reader"]; pin != 2 {
		t.Fatalf("prompts.recall_reader = %#v, want the number 2", pin)
	}
	if err := applyKeys(doc, []string{"prompts.recall_reader=0"}); err == nil {
		t.Fatal("prompts.recall_reader=0 accepted")
	}
	if err := applyKeys(doc, []string{"recall_reader.temperature=0.2"}); err != nil {
		t.Fatal(err)
	}
	if temp := reader["temperature"]; temp != 0.2 {
		t.Fatalf("models.recall_reader.temperature = %#v, want the number 0.2", temp)
	}
	for _, bad := range []string{"recall_reader.temperature=hot", "recall_reader.temperature=-0.1", "recall_reader.temperature=2.5"} {
		if err := applyKeys(doc, []string{bad}); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
}
