package memorome

import (
	"strings"
	"testing"

	"github.com/aenimalabs/kodama/internal/data"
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
	if err := AssertWriteForMode("compiled/events/x.md", "donation"); err != nil {
		t.Fatalf("donation → donor page: %v", err)
	}
	if err := AssertWriteForMode("compiled/kodama/themes/x.md", "interaction"); err != nil {
		t.Fatalf("interaction → kodama page: %v", err)
	}
	if err := AssertWriteForMode("compiled/kodama/themes/x.md", "donation"); err == nil {
		t.Fatal("donation must not write kodama compiled")
	}
	if err := AssertWriteForMode("compiled/events/x.md", "interaction"); err == nil {
		t.Fatal("interaction must not write donor compiled")
	}
	if err := AssertWriteForMode("../etc/passwd", "donation"); err == nil {
		t.Fatal("path escape must be rejected")
	}
}

func TestSearchFilter(t *testing.T) {
	donor := SearchFilter("donor", "kodama", "kodama")
	if donor != data.DonorCompiledFilter() {
		t.Fatal("donor role must ignore requested kodama subject")
	}
	listenerDefault := SearchFilter("listener", "", "")
	if listenerDefault != data.DonorCompiledFilter() {
		t.Fatal("listener default search is donor biography")
	}
	listenerKodama := SearchFilter("listener", "kodama", "")
	if listenerKodama != data.KodamaCompiledFilter() {
		t.Fatal("listener may request kodama subject")
	}
	ingest := SearchFilter("listener", "", "kodama")
	if ingest != data.KodamaCompiledFilter() {
		t.Fatal("interaction ingest defaultSubject kodama")
	}
}

func TestLogMDRelPath(t *testing.T) {
	if got := LogMDRelPath("compiled/kodama/entities/x.md"); got != KodamaLogMD {
		t.Fatalf("kodama log: %s", got)
	}
	if got := LogMDRelPath("compiled/events/x.md"); got != DonorLogMD {
		t.Fatalf("donor log: %s", got)
	}
	if !strings.HasPrefix(KodamaCurrentMD, data.KodamaCompiledPrefix) {
		t.Fatal("kodama current.md must live under kodama prefix")
	}
}
