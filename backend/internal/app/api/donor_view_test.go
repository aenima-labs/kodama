//go:build sqlite_fts5

package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestDonorView_HidesWhatListenersSaid(t *testing.T) {
	f := newAccessFixture(t)
	home := filepath.Join(config.MemoromeRoot(), "home")
	write := func(rel, body string) {
		t.Helper()
		file := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The database says whose session it was, whatever the file says.
	annas := "raw/transcripts/session-" + f.sessions["anna's session"] + ".md"
	donors := "raw/transcripts/session-" + f.sessions["donor's session"] + ".md"
	write(annas, "no front matter")
	write(donors, "no front matter")
	write("raw/transcripts/session-gone-listener.md", "---\nsession_id: gone-listener\nmode: interaction\n---\n\nhello")
	write("raw/transcripts/session-gone-donor.md", "---\nsession_id: gone-donor\nmode: donation\n---\n\nhello")
	write("raw/transcripts/session-sitting-1.md", "# Interview session 1\n")
	write("compiled/events/wedding.md", "the donor's life")
	write("compiled/kodama/index.md", "notes")
	write("compiled/kodama/listeners/anna/events/visit.md", "what Anna told Kodama")
	write("compiled/listeners/anna.md", "the old listener page")

	hidden := []string{
		annas, "raw/transcripts/session-gone-listener.md", "compiled/kodama/index.md",
		"compiled/kodama/listeners/anna/events/visit.md", "compiled/listeners/anna.md",
	}
	shown := []string{donors, "raw/transcripts/session-gone-donor.md", "raw/transcripts/session-sitting-1.md", "compiled/events/wedding.md"}

	for token, seesAll := range map[string]bool{"donor-home": false, "static-donor": false, "admin-donor": false, "static-admin": true} {
		code, body := f.do(http.MethodGet, "/v1/memoromes/home/tree", token, "")
		var entries []MemoromeFileEntry
		if err := json.Unmarshal([]byte(body), &entries); code != ok || err != nil {
			t.Fatalf("%s tree: %d %v", token, code, err)
		}
		var listed []string
		for _, e := range entries {
			listed = append(listed, e.Path)
		}
		check := func(rel string, want bool) {
			t.Helper()
			if got := slices.Contains(listed, rel); got != want {
				t.Errorf("%s: tree lists %s = %v, want %v", token, rel, got, want)
			}
			wantCode := http.StatusNotFound
			if want {
				wantCode = ok
			}
			if got, _ := f.do(http.MethodGet, "/v1/memoromes/home/file?path="+url.QueryEscape(rel), token, ""); got != wantCode {
				t.Errorf("%s reads %s: %d, want %d", token, rel, got, wantCode)
			}
		}
		for _, rel := range shown {
			check(rel, true)
		}
		for _, rel := range hidden {
			check(rel, seesAll)
		}
	}

	for _, rel := range []string{"./compiled/kodama/index.md", "compiled//kodama/index.md", "compiled/./listeners/anna.md", "raw//transcripts/session-gone-listener.md"} {
		if got, _ := f.do(http.MethodGet, "/v1/memoromes/home/file?path="+url.QueryEscape(rel), "donor-home", ""); got != http.StatusNotFound {
			t.Errorf("donor reads %s: %d, want 404", rel, got)
		}
	}
	if (donorView{}).shows("Compiled/Kodama/index.md") {
		t.Error("another case of a hidden folder is shown")
	}
}

func TestDonorView_NoDonorBearerOpensAListenerSession(t *testing.T) {
	f := newAccessFixture(t)
	for _, token := range []string{"static-donor", "donor-home", "admin-donor"} {
		for _, suffix := range []string{"", "/traces"} {
			if got, _ := f.do(http.MethodGet, "/v1/sessions/"+f.sessions["anna's session"]+suffix, token, ""); got != forbidden {
				t.Errorf("%s reads anna's session%s: %d, want 403", token, suffix, got)
			}
			if got, _ := f.do(http.MethodGet, "/v1/sessions/"+f.sessions["donor's session"]+suffix, token, ""); got != ok {
				t.Errorf("%s reads the donor's session%s: %d, want 200", token, suffix, got)
			}
		}
	}
}
