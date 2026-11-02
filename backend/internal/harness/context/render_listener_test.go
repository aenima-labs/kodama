package promptctx

import (
	"strings"
	"testing"
)

func TestWorkingMemoryNamesThePasskeyListener(t *testing.T) {
	t.Parallel()
	got, err := RenderWorkingMemory(Turn{Brief: BriefView{
		Present: true, DonorName: "Aino Kaarnisto", HasListener: true,
		ListenerName: "Anton Chernov", ListenerRelationship: "Kodama representative",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "You are talking with Anton Chernov (Kodama representative). Address them by name.") {
		t.Fatalf("listener not named:\n%s", got)
	}
	if !strings.Contains(got, "first meeting") {
		t.Fatalf("first-meeting line lost:\n%s", got)
	}
}

func TestWorkingMemoryAnonymousListenerIsNotNamed(t *testing.T) {
	t.Parallel()
	got, err := RenderWorkingMemory(Turn{Brief: BriefView{Present: true, DonorName: "Aino Kaarnisto", HasListener: true}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "You are talking with") {
		t.Fatalf("anonymous listener named:\n%s", got)
	}
}
