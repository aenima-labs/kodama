package memorome

import (
	"fmt"
	"strings"

	"github.com/aenimalabs/kodama/memorome/store"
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

// KodamaCurrentFor is a listener's conversation briefing.
func KodamaCurrentFor(listenerID string) string {
	return store.ListenerCompiledPrefix(listenerID) + "synthesis/current.md"
}

// KodamaIndexFor is a listener's compiled-memory index.
func KodamaIndexFor(listenerID string) string {
	return store.ListenerCompiledPrefix(listenerID) + "index.md"
}

// KodamaLogFor is a listener's compiled-memory change log.
func KodamaLogFor(listenerID string) string {
	return store.ListenerCompiledPrefix(listenerID) + "log.md"
}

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
	if store.IsKodamaPath(path) {
		return SubjectKodama
	}
	return SubjectDonor
}

// LogMDRelPath is the changelog file for the subject that owns pagePath.
func LogMDRelPath(pagePath string) string {
	if id := store.ListenerOfPath(pagePath); id != "" {
		return KodamaLogFor(id)
	}
	if SubjectOf(pagePath) == SubjectKodama {
		return KodamaLogMD
	}
	return DonorLogMD
}

// AssertWriteForMode rejects cross-subject writes. Donation-mode ingest
// owns the donor compiled tree; interaction-mode ingest owns only the
// listener's own folder under compiled/kodama/listeners/. Listener facts
// must never be filed as if the donor said them, nor under another listener.
func AssertWriteForMode(relPath, mode, listenerID string) error {
	p, err := store.NormalizeCompiledPath(relPath)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(p, store.CompiledPrefix) {
		return fmt.Errorf("memorome write path must start with %s", store.CompiledPrefix)
	}
	kodama := store.IsKodamaPath(p)
	switch mode {
	case "interaction":
		if !kodama || !store.InListenerMemory(p, listenerID) {
			return fmt.Errorf("interaction ingest may only write under %s", store.ListenerCompiledPrefix(listenerID))
		}
	default:
		if kodama {
			return fmt.Errorf("donation ingest may not write under %s", store.KodamaCompiledPrefix)
		}
	}
	return nil
}

// SearchFilter maps a session role plus an optional requested subject onto
// a page filter. The donor/interviewer role always searches donor compiled
// (KDL-08: listener compiled must not leak into a donor session). Empty
// requested subject uses defaultSubject (memorizer ingest of interaction
// sessions defaults to kodama).
func SearchFilter(role, requested, defaultSubject, listenerID string) store.PageFilter {
	if role == "donor" {
		return store.DonorCompiledFilter()
	}
	subj := requested
	if subj == "" {
		subj = defaultSubject
	}
	if subj == string(SubjectKodama) {
		return store.ListenerCompiledFilter(listenerID)
	}
	return store.DonorCompiledFilter()
}
