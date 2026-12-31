package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
)

const (
	// BillingOK means a recent probe reached the provider and it accepted the call.
	BillingOK = "ok"
	// BillingExhausted means the provider rejected the probe for quota or billing.
	BillingExhausted = "exhausted"
	// BillingUnknown means the probe did not run or failed for a reason that
	// is not an empty account (network, auth, a malformed probe).
	BillingUnknown = "unknown"

	billingCacheTTL     = 10 * time.Minute
	billingProbeTimeout = 4 * time.Second
)

// billingStatus is the result of one provider probe.
type billingStatus struct {
	State  string
	Detail string
}

type billingCacheEntry struct {
	status billingStatus
	until  time.Time
}

var (
	billingMu       sync.Mutex
	billingCache    = map[string]billingCacheEntry{}
	billingHTTP     = &http.Client{Timeout: billingProbeTimeout}
	billingProbe    = probeBillingLive
	billingCacheFor = billingCacheTTL

	// elevenLabsSubscriptionURL is the subscription endpoint. Tests point it
	// at an httptest server.
	elevenLabsSubscriptionURL = "https://api.elevenlabs.io/v1/user/subscription"
)

func resetBillingCache() {
	billingMu.Lock()
	billingCache = map[string]billingCacheEntry{}
	billingMu.Unlock()
}

// probeBilling returns billing for each cloud provider that has an API key.
// Results are cached so opening model settings does not probe on every load.
// A probe error never fails the catalog.
// ExhaustedProviders returns cloud providers whose latest probe was rejected
// for quota or billing. An empty config or a failed probe returns nothing.
func ExhaustedProviders(ctx context.Context, cfg *config.Config) []string {
	var out []string
	for id, st := range probeBilling(ctx, cfg) {
		if st.State == BillingExhausted {
			out = append(out, id)
		}
	}
	return out
}

func probeBilling(ctx context.Context, cfg *config.Config) map[string]billingStatus {
	if billingProbe == nil || cfg == nil {
		return nil
	}
	return billingProbe(ctx, cfg)
}

func probeBillingLive(ctx context.Context, cfg *config.Config) map[string]billingStatus {
	ctx, cancel := context.WithTimeout(ctx, billingProbeTimeout)
	defer cancel()

	type job struct {
		id string
		fn func(context.Context) billingStatus
	}
	var jobs []job
	if cfg.Models.OpenAIAPIKey != "" {
		jobs = append(jobs, job{"openai", func(ctx context.Context) billingStatus {
			return cachedBilling("openai", cfg.Models.OpenAIAPIKey, func() billingStatus {
				return probeOpenAI(ctx, cfg)
			})
		}})
	}
	if cfg.Models.AnthropicAPIKey != "" {
		jobs = append(jobs, job{"anthropic", func(ctx context.Context) billingStatus {
			return cachedBilling("anthropic", cfg.Models.AnthropicAPIKey, func() billingStatus {
				return probeAnthropic(ctx, cfg)
			})
		}})
	}
	if cfg.Models.GeminiProject != "" {
		jobs = append(jobs, job{"gemini", func(ctx context.Context) billingStatus {
			return cachedBilling("gemini", cfg.Models.GeminiProject+"/"+GeminiLocation(cfg), func() billingStatus {
				return probeGemini(ctx, cfg)
			})
		}})
	}
	if cfg.Models.ElevenLabsAPIKey != "" {
		jobs = append(jobs, job{"elevenlabs", func(ctx context.Context) billingStatus {
			return cachedBilling("elevenlabs", cfg.Models.ElevenLabsAPIKey, func() billingStatus {
				return probeElevenLabs(ctx, cfg.Models.ElevenLabsAPIKey)
			})
		}})
	}
	if len(jobs) == 0 {
		return nil
	}

	out := make(map[string]billingStatus, len(jobs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := j.fn(ctx)
			mu.Lock()
			out[j.id] = st
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func cachedBilling(provider, secret string, probe func() billingStatus) billingStatus {
	key := provider + ":" + shortHash(secret)
	now := time.Now()
	billingMu.Lock()
	if ent, ok := billingCache[key]; ok && now.Before(ent.until) {
		billingMu.Unlock()
		return ent.status
	}
	billingMu.Unlock()

	st := probe()
	billingMu.Lock()
	billingCache[key] = billingCacheEntry{status: st, until: time.Now().Add(billingCacheFor)}
	billingMu.Unlock()
	return st
}

func shortHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:8])
}

func applyBilling(statuses map[string]billingStatus, groups ...[]ProviderOption) {
	if len(statuses) == 0 {
		return
	}
	for _, group := range groups {
		for i := range group {
			st, ok := statuses[group[i].ID]
			if !ok || !group[i].Available || st.State == "" {
				continue
			}
			group[i].Billing = st.State
			group[i].BillingDetail = st.Detail
		}
	}
}

func probeOpenAI(ctx context.Context, cfg *config.Config) billingStatus {
	base := cfg.Models.OpenAIBaseURL
	if base == "" {
		base = "https://api.openai.com"
	}
	model := cfg.Models.OpenAIModel
	if model == "" {
		model = "gpt-5.6-luna"
	}
	body, _ := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": "hi"},
		},
		"max_completion_tokens": 16,
	})
	return probePOST(ctx, strings.TrimRight(base, "/")+"/v1/chat/completions", body, map[string]string{
		"Authorization": "Bearer " + cfg.Models.OpenAIAPIKey,
		"Content-Type":  "application/json",
	})
}

func probeGemini(ctx context.Context, cfg *config.Config) billingStatus {
	token, err := geminiAccessToken(ctx)
	if err != nil {
		return billingStatus{State: BillingUnknown, Detail: clipBillingDetail(err.Error())}
	}
	// Probe the model this deployment actually calls. A different model can
	// answer 429 "quota exceeded, limit: 0" just because it has no free-tier
	// allotment, which is not the account being out of credits.
	body, _ := json.Marshal(map[string]any{
		"model": GeminiWireModel(GeminiModelID(cfg)),
		"messages": []map[string]string{
			{"role": "user", "content": "hi"},
		},
		"max_completion_tokens": 16,
	})
	return probePOST(ctx, GeminiOpenAIBase(cfg)+"/chat/completions", body, map[string]string{
		"Authorization": "Bearer " + token,
		"Content-Type":  "application/json",
	})
}

func probeAnthropic(ctx context.Context, cfg *config.Config) billingStatus {
	base := cfg.Models.AnthropicBaseURL
	if base == "" {
		base = "https://api.anthropic.com"
	}
	// Haiku is the cheapest probe. A credit-balance rejection comes back on
	// any model, so this does not have to be the profile's selected one.
	body, _ := json.Marshal(map[string]any{
		"model":      "claude-haiku-4-5",
		"max_tokens": 1,
		"messages": []map[string]string{
			{"role": "user", "content": "hi"},
		},
	})
	return probePOST(ctx, strings.TrimRight(base, "/")+"/v1/messages", body, map[string]string{
		"x-api-key":         cfg.Models.AnthropicAPIKey,
		"anthropic-version": "2023-06-01",
		"Content-Type":      "application/json",
	})
}

func probeElevenLabs(ctx context.Context, apiKey string) billingStatus {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, elevenLabsSubscriptionURL, nil)
	if err != nil {
		return billingStatus{State: BillingUnknown, Detail: clipBillingDetail(err.Error())}
	}
	req.Header.Set("xi-api-key", apiKey)
	resp, err := billingHTTP.Do(req)
	if err != nil {
		return billingStatus{State: BillingUnknown, Detail: clipBillingDetail(err.Error())}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode != http.StatusOK {
		return classifyProviderHTTP(resp.StatusCode, string(raw))
	}
	var sub struct {
		CharacterCount int    `json:"character_count"`
		CharacterLimit int    `json:"character_limit"`
		Status         string `json:"status"`
	}
	if err := json.Unmarshal(raw, &sub); err != nil {
		return billingStatus{State: BillingUnknown, Detail: "could not read ElevenLabs subscription"}
	}
	if exhausted, detail := elevenLabsQuota(sub.CharacterCount, sub.CharacterLimit, sub.Status); exhausted {
		return billingStatus{State: BillingExhausted, Detail: detail}
	}
	return billingStatus{State: BillingOK}
}

func probePOST(ctx context.Context, url string, body []byte, headers map[string]string) billingStatus {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return billingStatus{State: BillingUnknown, Detail: clipBillingDetail(err.Error())}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := billingHTTP.Do(req)
	if err != nil {
		return billingStatus{State: BillingUnknown, Detail: clipBillingDetail(err.Error())}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	return classifyProviderHTTP(resp.StatusCode, string(raw))
}

// classifyProviderHTTP maps a probe response to a billing state.
// Quota, credit-balance, HTTP 402, and a billing 429 are exhausted.
// Anything else that is not 2xx stays unknown so a blip is not an empty account.
func classifyProviderHTTP(status int, body string) billingStatus {
	low := strings.ToLower(body)
	// Gemini (and other hosts) use "quota exceeded" for a per-model rate
	// limit, including limit: 0 on a model with no free tier. That is not an
	// empty account. OpenAI billing failures carry insufficient_quota.
	if isRateLimitNotBilling(status, low) {
		detail := clipBillingDetail(body)
		if detail == "" {
			detail = "rate limited"
		}
		return billingStatus{State: BillingUnknown, Detail: detail}
	}
	quota := strings.Contains(low, "insufficient_quota") ||
		strings.Contains(low, "quota_exceeded") ||
		strings.Contains(low, "quota exceeded") ||
		strings.Contains(low, "credit balance") ||
		strings.Contains(low, "payment required")
	billing429 := status == http.StatusTooManyRequests &&
		(strings.Contains(low, "insufficient_quota") || strings.Contains(low, "quota_exceeded") || strings.Contains(low, "credit balance"))
	if status == http.StatusPaymentRequired || quota || billing429 {
		detail := clipBillingDetail(body)
		if detail == "" {
			detail = "out of credits"
		}
		return billingStatus{State: BillingExhausted, Detail: detail}
	}
	if status >= 200 && status < 300 {
		return billingStatus{State: BillingOK}
	}
	detail := clipBillingDetail(body)
	if detail == "" {
		detail = http.StatusText(status)
	}
	return billingStatus{State: BillingUnknown, Detail: detail}
}

// isRateLimitNotBilling reports a 429 that is a throughput cap, not a bill.
func isRateLimitNotBilling(status int, low string) bool {
	if status != http.StatusTooManyRequests {
		return false
	}
	if strings.Contains(low, "insufficient_quota") || strings.Contains(low, "quota_exceeded") {
		return false
	}
	return strings.Contains(low, "rate-limit") ||
		strings.Contains(low, "rate limit") ||
		strings.Contains(low, "resource_exhausted") ||
		strings.Contains(low, "free_tier") ||
		strings.Contains(low, "limit: 0")
}

// elevenLabsQuota reports whether a subscription payload is out of credits.
// "active", "trialing", and "free" still count as active; a character count
// that has reached the limit does not.
func elevenLabsQuota(count, limit int, status string) (bool, string) {
	st := strings.ToLower(strings.TrimSpace(status))
	switch st {
	case "", "active", "trialing", "free":
	default:
		return true, "ElevenLabs subscription is " + st
	}
	if limit > 0 && count >= limit {
		return true, "ElevenLabs character quota reached"
	}
	return false, ""
}

func clipBillingDetail(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "…"
	}
	return s
}
