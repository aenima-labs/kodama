package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aenimalabs/kodama/internal/config"
)

func TestClassifyProviderHTTP(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   string
	}{
		{http.StatusOK, `{"ok":true}`, BillingOK},
		{http.StatusPaymentRequired, `payment required`, BillingExhausted},
		{http.StatusTooManyRequests, `{"error":{"code":"insufficient_quota"}}`, BillingExhausted},
		{http.StatusBadRequest, `Your credit balance is too low`, BillingExhausted},
		{http.StatusTooManyRequests, `rate limit exceeded, retry later`, BillingUnknown},
		{http.StatusTooManyRequests, `You exceeded your current quota, please check your plan and billing details. https://ai.google.dev/gemini-api/docs/rate-limits * Quota exceeded for metric: generate_content_free_tier_requests, limit: 0, model: gemini-3.5-flash-lite`, BillingUnknown},
		{http.StatusTooManyRequests, `{"error":{"message":"You exceeded your current quota, please check your plan and billing details.","code":"insufficient_quota"}}`, BillingExhausted},
		{http.StatusUnauthorized, `invalid api key`, BillingUnknown},
	}
	for _, tc := range cases {
		got := classifyProviderHTTP(tc.status, tc.body)
		if got.State != tc.want {
			t.Errorf("status %d body %q: state %q, want %q", tc.status, tc.body, got.State, tc.want)
		}
	}
}

func TestElevenLabsQuota(t *testing.T) {
	if exhausted, _ := elevenLabsQuota(10, 100, "active"); exhausted {
		t.Fatal("active subscription under the limit must not be exhausted")
	}
	if exhausted, detail := elevenLabsQuota(100, 100, "active"); !exhausted || detail == "" {
		t.Fatalf("limit reached: exhausted=%v detail=%q", exhausted, detail)
	}
	if exhausted, _ := elevenLabsQuota(0, 0, "past_due"); !exhausted {
		t.Fatal("past_due subscription must be exhausted")
	}
	if exhausted, _ := elevenLabsQuota(1, 100, "free"); exhausted {
		t.Fatal("free tier under the limit must not be exhausted")
	}
}

func TestProbeBillingLive_OpenAIQuotaAndCache(t *testing.T) {
	resetBillingCache()
	t.Cleanup(resetBillingCache)

	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"code":"insufficient_quota","message":"exceeded your current quota"}}`))
	}))
	defer srv.Close()

	cfg := baseConfig()
	cfg.Models.OpenAIAPIKey = "sk-test"
	cfg.Models.OpenAIBaseURL = srv.URL
	cfg.Models.OpenAIModel = "gpt-5.6-luna"

	st := probeBillingLive(context.Background(), cfg)["openai"]
	if st.State != BillingExhausted {
		t.Fatalf("state = %q, want exhausted (%s)", st.State, st.Detail)
	}
	again := probeBillingLive(context.Background(), cfg)["openai"]
	if again.State != BillingExhausted {
		t.Fatalf("cached state = %q", again.State)
	}
	if hits != 1 {
		t.Fatalf("probe hits = %d, want 1 (second call served from cache)", hits)
	}
}

func TestProbeBillingLive_ElevenLabsCharacterLimit(t *testing.T) {
	resetBillingCache()
	t.Cleanup(resetBillingCache)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("xi-api-key") != "el-test" {
			t.Errorf("xi-api-key = %q", r.Header.Get("xi-api-key"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"character_count":1000,"character_limit":1000,"status":"active"}`))
	}))
	defer srv.Close()

	orig := elevenLabsSubscriptionURL
	elevenLabsSubscriptionURL = srv.URL
	t.Cleanup(func() { elevenLabsSubscriptionURL = orig })

	cfg := baseConfig()
	cfg.Models.ElevenLabsAPIKey = "el-test"
	st := probeBillingLive(context.Background(), cfg)["elevenlabs"]
	if st.State != BillingExhausted {
		t.Fatalf("state = %q detail %q, want exhausted", st.State, st.Detail)
	}
}

func TestProbeBillingLive_AnthropicCreditBalance(t *testing.T) {
	resetBillingCache()
	t.Cleanup(resetBillingCache)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"Your credit balance is too low to access the Anthropic API."}}`))
	}))
	defer srv.Close()

	cfg := baseConfig()
	cfg.Models.AnthropicAPIKey = "ant-test"
	cfg.Models.AnthropicBaseURL = srv.URL
	st := probeBillingLive(context.Background(), cfg)["anthropic"]
	if st.State != BillingExhausted {
		t.Fatalf("state = %q detail %q, want exhausted", st.State, st.Detail)
	}
}

func TestProbeBillingLive_GeminiVertex(t *testing.T) {
	resetBillingCache()
	t.Cleanup(resetBillingCache)

	orig := geminiAccessToken
	geminiAccessToken = func(context.Context) (string, error) { return "ya29.test", nil }
	t.Cleanup(func() { geminiAccessToken = orig })

	var gotAuth, gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(raw, &body)
		gotModel = body.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	cfg := baseConfig()
	cfg.Models.GeminiProject = "kodama-500509"
	cfg.Models.GeminiLocation = "global"
	cfg.Models.GeminiModel = "gemini-3.8-flash"
	cfg.Models.GeminiBaseURL = srv.URL
	st := probeBillingLive(context.Background(), cfg)["gemini"]
	if st.State != BillingOK {
		t.Fatalf("state = %q detail %q, want ok", st.State, st.Detail)
	}
	if gotAuth != "Bearer ya29.test" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if gotModel != "google/gemini-3.8-flash" {
		t.Fatalf("model = %q", gotModel)
	}
}

func TestProbeBillingLive_GeminiAuthFailureIsUnknown(t *testing.T) {
	resetBillingCache()
	t.Cleanup(resetBillingCache)

	orig := geminiAccessToken
	geminiAccessToken = func(context.Context) (string, error) {
		return "", fmt.Errorf("adc missing")
	}
	t.Cleanup(func() { geminiAccessToken = orig })

	cfg := baseConfig()
	cfg.Models.GeminiProject = "kodama-500509"
	st := probeBillingLive(context.Background(), cfg)["gemini"]
	if st.State != BillingUnknown {
		t.Fatalf("state = %q detail %q, want unknown", st.State, st.Detail)
	}
}

func TestOptions_AttachesExhaustedBilling(t *testing.T) {
	orig := billingProbe
	t.Cleanup(func() { billingProbe = orig })
	billingProbe = func(context.Context, *config.Config) map[string]billingStatus {
		return map[string]billingStatus{
			"openai":     {State: BillingExhausted, Detail: "insufficient_quota"},
			"elevenlabs": {State: BillingExhausted, Detail: "character quota reached"},
		}
	}

	cfg := baseConfig()
	cfg.Models.OpenAIAPIKey = "k"
	cfg.Models.ElevenLabsAPIKey = "k"
	opts := Options(context.Background(), cfg)

	openai := findProvider(t, opts.STT.Providers, "openai")
	if !openai.Available {
		t.Fatal("exhausted OpenAI must stay selectable")
	}
	if openai.Billing != BillingExhausted || openai.BillingDetail != "insufficient_quota" {
		t.Fatalf("openai billing = %q %q", openai.Billing, openai.BillingDetail)
	}
	llm := findProvider(t, opts.LLM.Providers, "openai")
	if llm.Billing != BillingExhausted {
		t.Fatalf("llm openai billing = %q, want it on every stage", llm.Billing)
	}
	el := findProvider(t, opts.TTS.Providers, "elevenlabs")
	if el.Billing != BillingExhausted {
		t.Fatalf("elevenlabs billing = %q", el.Billing)
	}
	local := findProvider(t, opts.STT.Providers, "local")
	if local.Billing != "" {
		t.Fatalf("local billing = %q, want empty", local.Billing)
	}
}
