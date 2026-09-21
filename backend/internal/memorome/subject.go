package memorome

import (
	"fmt"
	"strings"

	"github.com/aenimalabs/kodama/internal/data"
)

// Subject is which compiled memorome a page belongs to. One presence
// has two subjects that share SCHEMA.md, the indexer, and memorome_*
// tools; they are isolated at search/write time.
type Subject string

const (
	SubjectDonor  Subject = "donor"
	SubjectKodama Subject = "kodama"
)

const (
	DonorLogMD      = "compiled/log.md"
	KodamaLogMD     = "compiled/kodama/log.md"
	DonorCurrentMD  = "compiled/synthesis/current.md"
	KodamaCurrentMD = "compiled/kodama/synthesis/current.md"
	DonorIndexMD    = "compiled/index.md"
	KodamaIndexMD   = "compiled/kodama/index.md"
)

// SubjectForMode is the compiled subject an ingest pass of [mode] writes.
func SubjectForMode(mode string) Subject {
	if mode == "interaction" {
		return SubjectKodama
	}
	return SubjectDonor
}

// SubjectOf classifies a relative compiled path. Anything not under
// compiled/kodama/ is the donor subject (including compiled/listeners/,
// which is deprecated).
func SubjectOf(path string) Subject {
	if data.IsKodamaPath(path) {
		return SubjectKodama
	}
	return SubjectDonor
}

// LogMDRelPath is the changelog file for the subject that owns pagePath.
func LogMDRelPath(pagePath string) string {
	if SubjectOf(pagePath) == SubjectKodama {
		return KodamaLogMD
	}
	return DonorLogMD
}

// AssertWriteForMode rejects cross-subject writes. Donation-mode ingest
// owns the donor compiled tree; interaction-mode ingest owns compiled/kodama/
// only. Listener facts must never be filed as if the donor said them.
func AssertWriteForMode(relPath, mode string) error {
	p, err := data.NormalizeCompiledPath(relPath)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(p, data.CompiledPrefix) {
		return fmt.Errorf("memorome write path must start with %s", data.CompiledPrefix)
	}
	kodama := data.IsKodamaPath(p)
	switch mode {
	case "interaction":
		if !kodama {
			return fmt.Errorf("interaction ingest may only write under %s", data.KodamaCompiledPrefix)
		}
	default:
		if kodama {
			return fmt.Errorf("donation ingest may not write under %s", data.KodamaCompiledPrefix)
		}
	}
	return nil
}

// SearchFilter maps a session role plus an optional requested subject onto
// a page filter. The donor/interviewer role always searches donor compiled
// (KDL-08: listener compiled must not leak into a donor session). Empty
// requested subject uses defaultSubject (memorizer ingest of interaction
// sessions defaults to kodama).
func SearchFilter(role, requested, defaultSubject string) data.PageFilter {
	if role == "donor" {
		return data.DonorCompiledFilter()
	}
	subj := requested
	if subj == "" {
		subj = defaultSubject
	}
	if subj == string(SubjectKodama) {
		return data.KodamaCompiledFilter()
	}
	return data.DonorCompiledFilter()
}
