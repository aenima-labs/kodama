package harness

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/harness/guardrails"
)

// familyPhoto is one row of raw/media/photos/photos.md: a photo the donor
// captioned and the compiled page that tells its moment.
type familyPhoto struct {
	File, Year, Who, Caption, Page string
}

// photoCataloguePath is the catalogue inside a presence's memorome.
const photoCataloguePath = "raw/media/photos/photos.md"

// parsePhotoCatalogue reads the markdown table in photos.md:
//
//	| File | Year | Who | Caption | Page |
//	| `dance-1972.jpg` | 1972 | Aina, Elias | The dance hall... | `events/meeting-elias.md` |
func parsePhotoCatalogue(md string) []familyPhoto {
	var out []familyPhoto
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) < 5 {
			continue
		}
		for i := range cells {
			cells[i] = strings.Trim(strings.TrimSpace(cells[i]), "`")
		}
		if !photoFileName(cells[0]) || !strings.HasSuffix(cells[4], ".md") {
			continue
		}
		out = append(out, familyPhoto{
			File: cells[0], Year: cells[1], Who: cells[2], Caption: cells[3],
			Page: "compiled/" + strings.TrimPrefix(cells[4], "compiled/"),
		})
	}
	return out
}

func photoFileName(s string) bool {
	ext := strings.ToLower(filepath.Ext(s))
	return s != "" && !strings.ContainsAny(s, "/\\ ") && (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp")
}

// pickPhoto returns the first photo of the first cited page that has one this
// session has not shown yet.
func pickPhoto(catalogue []familyPhoto, cites []string, shown map[string]bool) (familyPhoto, bool) {
	for _, cite := range cites {
		cite = "compiled/" + strings.TrimPrefix(strings.TrimPrefix(cite, "/"), "compiled/")
		for _, p := range catalogue {
			if p.Page == cite && !shown[p.File] {
				return p, true
			}
		}
	}
	return familyPhoto{}, false
}

// photoCatalogue loads photos.md from the presence's memorome once per
// session. A memorome without one has no photos to show.
func (vs *VoiceSession) photoCatalogue() []familyPhoto {
	vs.photosOnce.Do(func() {
		slug := vs.deps.PresenceSlug
		if slug == "" {
			return
		}
		b, err := os.ReadFile(filepath.Join(config.MemoromeRoot(), slug, filepath.FromSlash(photoCataloguePath)))
		if err != nil {
			return
		}
		vs.photos = parsePhotoCatalogue(string(b))
	})
	return vs.photos
}

// choosePhoto picks the family photo of a page the delivered reply cites and
// records it on the turn (out.Photo) before the turn is stored, so the stored
// turn and evals name it. revealPhoto sends it once the reply is out. A tour
// beat gets its layer card instead (tour.go).
func (vs *VoiceSession) choosePhoto(out *TurnOutcome) map[string]string {
	if vs.role != "listener" {
		return nil
	}
	if card, beat := vs.tourCard(out); beat {
		return card
	}
	if vs.shownPhotos == nil {
		vs.shownPhotos = map[string]bool{}
	}
	msg, ok := photoReveal(out, vs.photoCatalogue(), vs.shownPhotos)
	if !ok {
		return nil
	}
	out.Photo = msg["file"]
	return msg
}

// revealPhoto puts the chosen photo on the listener's screen.
func (vs *VoiceSession) revealPhoto(msg map[string]string) {
	if msg != nil {
		vs.publishJSON(msg)
	}
}

// photoReveal is the reveal.photo message for a turn, if any, and marks the
// photo shown. It stays quiet when a guard replaced or reframed the reply,
// or when nothing was cited, so a photo never sits beside a decline. A reply
// that cites a page and abstains on one detail still gets the page's photo:
// on 16 Nov 2026 "She said it was a Saturday dance hall in Tampere, May 1972;
// she never named the hall" cited meeting-elias.md, and the dance photo
// never came up.
func photoReveal(out *TurnOutcome, catalogue []familyPhoto, shown map[string]bool) (map[string]string, bool) {
	if out == nil || out.Reply == "" || len(out.CitePaths) == 0 {
		return nil, false
	}
	if g := out.Gate.Output; g != "" && g != guardrails.GateAllow {
		return nil, false
	}
	photo, ok := pickPhoto(catalogue, out.CitePaths, shown)
	if !ok {
		return nil, false
	}
	shown[photo.File] = true
	return map[string]string{
		"type":    "reveal.photo",
		"file":    photo.File,
		"year":    photo.Year,
		"who":     photo.Who,
		"caption": photo.Caption,
		"page":    photo.Page,
	}, true
}
