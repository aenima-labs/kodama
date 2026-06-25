package harness_test

import (
	"testing"

	"github.com/aenimalabs/kodama/internal/harness"
)

func TestSanitizeForSpeech(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "bold removed",
			input: "He was **very** dedicated.",
			want:  "He was very dedicated.",
		},
		{
			name:  "double asterisks stripped from bold name",
			input: "**Name:** Elias Karvonen",
			want:  "Name: Elias Karvonen",
		},
		{
			name:  "italic removed",
			input: "He worked *tirelessly* for decades.",
			want:  "He worked tirelessly for decades.",
		},
		{
			name:  "inline code removed",
			input: "The command `go build` builds the binary.",
			want:  "The command go build builds the binary.",
		},
		{
			name:  "header stripped",
			input: "# Elias Karvonen",
			want:  "Elias Karvonen",
		},
		{
			name:  "block-quote stripped",
			input: "> He always said honesty is everything.",
			want:  "He always said honesty is everything.",
		},
		{
			name:  "unordered list stripped",
			input: "- First item\n- Second item",
			want:  "First item Second item",
		},
		{
			name:  "link becomes label",
			input: "See [the wiki](https://example.com) for details.",
			want:  "See the wiki for details.",
		},
		{
			name:  "image becomes alt text",
			input: "![A photo of Elias](photo.jpg)",
			want:  "A photo of Elias",
		},
		{
			name:  "plain text unchanged",
			input: "He worked for the railways for 34 years.",
			want:  "He worked for the railways for 34 years.",
		},
		{
			name:  "horizontal rule removed",
			input: "Before\n---\nAfter",
			want:  "Before After",
		},
		{
			name:  "empty string",
			input: "",
			want:  "",
		},
		{
			name:  "only whitespace collapsed",
			input: "  Hello   world  ",
			want:  "Hello world",
		},
		{
			name:  "mixed bold and italic",
			input: "He was ***incredibly*** brave.",
			want:  "He was incredibly brave.",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := harness.SanitizeForSpeech(tc.input)
			if got != tc.want {
				t.Errorf("SanitizeForSpeech(%q)\n  got  %q\n  want %q", tc.input, got, tc.want)
			}
		})
	}
}
