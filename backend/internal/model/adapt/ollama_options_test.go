package adapt

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func TestOllama_NumCtxAndThinkGoOnTheWire(t *testing.T) {
	cases := []struct {
		name      string
		numCtx    int
		think     string
		wantCtx   any
		wantThink any
	}{
		{name: "unset sends neither", wantCtx: nil, wantThink: nil},
		{name: "num_ctx and think off", numCtx: 32768, think: "off", wantCtx: float64(32768), wantThink: false},
		{name: "think on", think: "on", wantCtx: nil, wantThink: true},
		{name: "think level", think: "low", wantCtx: nil, wantThink: "low"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotBody map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				if err := json.Unmarshal(raw, &gotBody); err != nil {
					t.Errorf("decode body: %v", err)
				}
				_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"ok"},"done":true}` + "\n"))
			}))
			t.Cleanup(srv.Close)

			m := newTestOllama(t, srv.URL, "gemma4:e4b").WithNumCtx(tc.numCtx).WithThink(tc.think)
			req := &adkmodel.LLMRequest{Contents: []*genai.Content{genai.NewContentFromText("hi", genai.RoleUser)}}
			for _, err := range m.GenerateContent(t.Context(), req, false) {
				if err != nil {
					t.Fatalf("GenerateContent: %v", err)
				}
			}
			opts, _ := gotBody["options"].(map[string]any)
			if opts["num_ctx"] != tc.wantCtx {
				t.Errorf("num_ctx = %#v, want %#v", opts["num_ctx"], tc.wantCtx)
			}
			if gotBody["think"] != tc.wantThink {
				t.Errorf("think = %#v, want %#v", gotBody["think"], tc.wantThink)
			}
		})
	}
}
