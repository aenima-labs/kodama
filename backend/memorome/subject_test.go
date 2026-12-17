package memorome

import (
	"reflect"
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/memorome/store"
)

func TestSubjectOf(t *testing.T) {
	if SubjectOf("compiled/events/railway-career.md") != SubjectDonor {
		t.Fatal("donor event path should be donor subject")
	}
	if SubjectOf("compiled/kodama/synthesis/current.md") != SubjectKodama {
		t.Fatal("kodama current.md should be kodama subject")
	}
	if SubjectOf("compiled/listeners/abc.md") != SubjectDonor {
		t.Fatal("deprecated listener pages stay classified as donor tree (not kodama subject)")
	}
}

func TestAssertWriteForMode(t *testing.T) {
	own := "compiled/kodama/listeners/l1/themes/x.md"
	if err := AssertWriteForMode("compiled/events/x.md", "donation", ""); err != nil {
		t.Fatalf("donation → donor page: %v", err)
	}
	if err := AssertWriteForMode(own, "interaction", "l1"); err != nil {
		t.Fatalf("interaction → own listener page: %v", err)
	}
	if err := AssertWriteForMode(own, "interaction", "l2"); err == nil {
		t.Fatal("interaction must not write another listener's memory")
	}
	if err := AssertWriteForMode("compiled/kodama/themes/x.md", "interaction", "l1"); err == nil {
		t.Fatal("interaction must not write the shared kodama tree")
	}
	if err := AssertWriteForMode(own, "donation", ""); err == nil {
		t.Fatal("donation must not write kodama compiled")
	}
	if err := AssertWriteForMode("compiled/events/x.md", "interaction", "l1"); err == nil {
		t.Fatal("interaction must not write donor compiled")
	}
	if err := AssertWriteForMode("../etc/passwd", "donation", ""); err == nil {
		t.Fatal("path escape must be rejected")
	}
}

func TestSearchFilter(t *testing.T) {
	donor := SearchFilter("donor", "kodama", "kodama", "l1")
	if !reflect.DeepEqual(donor, store.DonorCompiledFilter()) {
		t.Fatal("donor role must ignore requested kodama subject")
	}
	listenerDefault := SearchFilter("listener", "", "", "l1")
	if !reflect.DeepEqual(listenerDefault, store.DonorCompiledFilter()) {
		t.Fatal("listener default search is donor biography")
	}
	listenerKodama := SearchFilter("listener", "kodama", "", "l1")
	if !reflect.DeepEqual(listenerKodama, store.ListenerCompiledFilter("l1")) {
		t.Fatal("listener kodama search is their own memory only")
	}
	ingest := SearchFilter("listener", "", "kodama", "l2")
	if !reflect.DeepEqual(ingest, store.ListenerCompiledFilter("l2")) {
		t.Fatal("interaction ingest searches that listener's memory")
	}
}

func TestListenerPaths(t *testing.T) {
	if got := KodamaCurrentFor("a1b2"); got != "compiled/kodama/listeners/a1b2/synthesis/current.md" {
		t.Fatalf("current = %q", got)
	}
	if got := store.ListenerCompiledPrefix("../x"); got != "compiled/kodama/listeners/---x/" {
		t.Fatalf("unsafe id not neutralised: %q", got)
	}
	if got := LogMDRelPath("compiled/kodama/listeners/a1b2/events/e.md"); got != KodamaLogFor("a1b2") {
		t.Fatalf("listener log = %q", got)
	}
}

func TestLogMDRelPath(t *testing.T) {
	if got := LogMDRelPath("compiled/kodama/entities/x.md"); got != KodamaLogMD {
		t.Fatalf("kodama log: %s", got)
	}
	if got := LogMDRelPath("compiled/events/x.md"); got != DonorLogMD {
		t.Fatalf("donor log: %s", got)
	}
	if !strings.HasPrefix(KodamaCurrentMD, store.KodamaCompiledPrefix) {
		t.Fatal("kodama current.md must live under kodama prefix")
	}
}
