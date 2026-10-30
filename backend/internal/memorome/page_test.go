package memorome

import "testing"

func TestImportPage_NoFrontMatterUsesHeading(t *testing.T) {
	t.Parallel()
	meta, body, err := ImportPage("# Hello\n\ntext\n")
	if err != nil {
		t.Fatal(err)
	}
	EnsureTitle(meta, body, "compiled/entities/hello.md")
	if meta["title"] != "Hello" {
		t.Fatalf("title = %#v", meta["title"])
	}
	if body != "# Hello\n\ntext\n" {
		t.Fatalf("body = %q", body)
	}
}

func TestImportPage_RejectsInvalidYAML(t *testing.T) {
	t.Parallel()
	_, _, err := ImportPage("---\n: [\n---\n\nbody\n")
	if err == nil {
		t.Fatal("expected invalid front matter to fail")
	}
}

func TestExportPage_RoundTrip(t *testing.T) {
	t.Parallel()
	meta := map[string]any{
		"title": "Aino Karvonen",
		"tags":  []any{"entity", "person"},
	}
	body := "They met at a dance in Tampere in 1972.\n"
	exported, err := ExportPage(meta, body)
	if err != nil {
		t.Fatal(err)
	}
	got, gotBody, err := ImportPage(exported)
	if err != nil {
		t.Fatal(err)
	}
	if got["title"] != "Aino Karvonen" || gotBody != body {
		t.Fatalf("round trip meta=%#v body=%q", got, gotBody)
	}
}
