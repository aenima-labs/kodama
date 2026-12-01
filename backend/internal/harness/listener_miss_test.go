//go:build sqlite_fts5

package harness

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool/toolconfirmation"

	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/harness/tools"
)

type missToolCtx struct{ adkagent.StrictContextMock }

func (c *missToolCtx) ToolConfirmation() *toolconfirmation.ToolConfirmation { return nil }

func TestAbstainFilesAListenerMissOnlyInTheListenersFolder(t *testing.T) {
	bg := context.Background()
	db, err := data.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	presenceID, err := data.NewPresenceRepo(db).Create(bg, "Aina Kaarnisto", "donor-aina")
	if err != nil {
		t.Fatal(err)
	}
	pages := data.NewMemoromePageRepo(db)
	if _, err := pages.Upsert(bg, presenceID, "compiled/entities/aina.md", "Aina ran a weaving mill in Tampere.", `{"title":"Aina"}`, time.Now()); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	session := func(role, listener, name string) tools.SessionContext {
		return tools.SessionContext{
			PresenceID: presenceID, PresenceSlug: "donor-aina", MemoromeRoot: root, MemoromePages: pages,
			Role: role, ListenerID: listener, ListenerName: name, SessionID: "s-" + listener,
		}
	}
	anna, ben, donor := session("listener", "L_anna", "Anna"), session("listener", "L_ben", "Ben"), session("donor", "", "")
	abstained := TurnOutcome{Abstained: true, AbstainReason: "nothing on her schooling"}
	const question = "Where did Aina go to school?"

	vs := &VoiceSession{sessionID: "s-L_anna"}
	// Sessions that keep no listener memory, and replies that did not abstain,
	// file nothing.
	noMemory := anna
	noMemory.SessionOnlyMemory = true
	anonymous := anna
	anonymous.ListenerName = ""
	vs.noteListenerMiss(bg, anna, question, TurnOutcome{Reply: "She went to school in Pispala."})
	vs.noteListenerMiss(bg, noMemory, question, abstained)
	vs.noteListenerMiss(bg, anonymous, question, abstained)
	vs.noteListenerMiss(bg, donor, question, abstained)
	(&VoiceSession{sessionID: "eval", textMode: true}).noteListenerMiss(bg, anna, question, abstained)
	(&VoiceSession{sessionID: "eval", deps: VoiceSessionDeps{MemorizerJobsOff: true}}).noteListenerMiss(bg, anna, question, abstained)
	if all, _ := pages.List(bg, presenceID, "compiled/"); len(all) != 1 {
		t.Fatalf("pages = %v, want only the donor page", all)
	}

	vs.noteListenerMiss(bg, anna, question, abstained)
	vs.noteListenerMiss(bg, anna, "So, where did Aina go to school?", abstained)
	voids, err := pages.Voids(bg, presenceID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(voids) != 1 || voids[0].Origin != "listener_miss" || voids[0].Lifecycle != "open" {
		t.Fatalf("voids = %+v, want one open listener_miss", voids)
	}
	miss := voids[0].Path
	if !strings.HasPrefix(miss, "compiled/kodama/listeners/L_anna/voids/") {
		t.Fatalf("void at %s, want it under Anna's own voids/", miss)
	}

	search := func(sc tools.SessionContext, subject string) []string {
		t.Helper()
		out, err := tools.SearchPages(tools.WithSessionContext(bg, sc), tools.MemoromeSearchInput{Query: "school", K: 10, Subject: subject})
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, r := range out.Results {
			paths = append(paths, r.Path)
		}
		return paths
	}
	if got := search(anna, "kodama"); !slices.Contains(got, miss) {
		t.Errorf("Anna's own search = %v, want her void", got)
	}
	for name, got := range map[string][]string{
		"donor session":                 search(donor, ""),
		"donor asking for kodama":       search(donor, "kodama"),
		"Anna's donor search":           search(anna, ""),
		"another listener":              search(ben, "kodama"),
		"another listener, donor":       search(ben, ""),
		"Anna, listener_memory=session": search(noMemory, "kodama"),
	} {
		if slices.Contains(got, miss) {
			t.Errorf("%s found the listener miss: %v", name, got)
		}
	}
	if hits, err := pages.Search(bg, presenceID, "school", nil, "", 10, data.DonorCompiledFilter()); err != nil || len(hits) != 0 {
		t.Errorf("donor compiled search = %+v, %v; want nothing", hits, err)
	}

	read := func(sc tools.SessionContext) error {
		_, err := tools.ReadPage(tools.WithSessionContext(bg, sc), tools.MemoromeReadInput{Path: miss})
		return err
	}
	if err := read(anna); err != nil {
		t.Errorf("Anna reads her own void: %v", err)
	}
	for name, sc := range map[string]tools.SessionContext{"donor": donor, "Ben": ben, "Anna, listener_memory=session": noMemory} {
		if read(sc) == nil {
			t.Errorf("%s read the listener miss", name)
		}
	}
	list := func(sc tools.SessionContext) []string {
		ctx := &missToolCtx{StrictContextMock: adkagent.NewStrictContextMock(tools.WithSessionContext(bg, sc))}
		out, _ := tools.MemoromeList(ctx, tools.MemoromeListInput{Folder: "compiled/"})
		return out.Paths
	}
	for name, sc := range map[string]tools.SessionContext{"donor": donor, "Ben": ben} {
		if got := list(sc); slices.Contains(got, miss) {
			t.Errorf("%s lists the listener miss: %v", name, got)
		}
	}
}

func TestListenerMissSkip(t *testing.T) {
	named := tools.SessionContext{Role: "listener", ListenerID: "L_anna", ListenerName: "Anna", MemoromeRoot: "/m", PresenceSlug: "donor-aina", MemoromePages: data.NewMemoromePageRepo(nil)}
	if why := listenerMissSkip(named, false, false); why != "" {
		t.Errorf("a named listener's spoken session is skipped: %s", why)
	}
	for name, tc := range map[string]struct {
		edit              func(*tools.SessionContext)
		textMode, jobsOff bool
	}{
		"donor":                   {edit: func(sc *tools.SessionContext) { sc.Role = "donor" }},
		"anonymous":               {edit: func(sc *tools.SessionContext) { sc.ListenerName = "" }},
		"no listener":             {edit: func(sc *tools.SessionContext) { sc.ListenerID = "" }},
		"listener_memory=session": {edit: func(sc *tools.SessionContext) { sc.SessionOnlyMemory = true }},
		"text session":            {edit: func(*tools.SessionContext) {}, textMode: true},
		"memorizer.jobs=off":      {edit: func(*tools.SessionContext) {}, jobsOff: true},
		"no memorome":             {edit: func(sc *tools.SessionContext) { sc.MemoromeRoot = "" }},
	} {
		sc := named
		tc.edit(&sc)
		if listenerMissSkip(sc, tc.textMode, tc.jobsOff) == "" {
			t.Errorf("%s: a listener miss would be filed", name)
		}
	}
}
