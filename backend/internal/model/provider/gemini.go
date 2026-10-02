package provider

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/aenimalabs/kodama/internal/config"
)

// GeminiAccessToken returns a Vertex bearer token. Tests replace
// geminiAccessToken so probes never call Google. Production uses
// Application Default Credentials: the Cloud Run metadata server, or the
// laptop's gcloud ADC file.
func GeminiAccessToken(ctx context.Context) (string, error) {
	return geminiAccessToken(ctx)
}

// geminiAccessToken is the ADC hook. Tests in this package replace it.
var geminiAccessToken = adcAccessToken

var (
	geminiTSOnce sync.Once
	geminiTS     oauth2.TokenSource
	geminiTSErr  error
)

func adcAccessToken(ctx context.Context) (string, error) {
	geminiTSOnce.Do(func() {
		geminiTS, geminiTSErr = google.DefaultTokenSource(ctx, "https://www.googleapis.com/auth/cloud-platform")
	})
	if geminiTSErr != nil {
		return "", geminiTSErr
	}
	tok, err := geminiTS.Token()
	if err != nil {
		return "", err
	}
	if tok.AccessToken == "" {
		return "", fmt.Errorf("vertex: empty access token")
	}
	return tok.AccessToken, nil
}

// GeminiModelID is the catalog model id (no google/ prefix).
func GeminiModelID(cfg *config.Config) string {
	if cfg != nil && cfg.Models.GeminiModel != "" {
		return cfg.Models.GeminiModel
	}
	return "gemini-3.8-flash"
}

// GeminiLocation is the Vertex location. Empty config means global.
func GeminiLocation(cfg *config.Config) string {
	if cfg != nil && cfg.Models.GeminiLocation != "" {
		return cfg.Models.GeminiLocation
	}
	return "global"
}

// GeminiWireModel is the OpenAI-compat model id Vertex expects.
func GeminiWireModel(id string) string {
	if strings.HasPrefix(id, "google/") {
		return id
	}
	return "google/" + id
}

// GeminiOpenAIBase is the OpenAI-compat root for the billing probe and
// vision captions. gemini_base_url overrides it (tests). The chat LLM uses
// the genai Vertex client instead of this URL.
func GeminiOpenAIBase(cfg *config.Config) string {
	if cfg != nil && cfg.Models.GeminiBaseURL != "" {
		return strings.TrimRight(cfg.Models.GeminiBaseURL, "/")
	}
	loc := GeminiLocation(cfg)
	project := ""
	if cfg != nil {
		project = cfg.Models.GeminiProject
	}
	host := "https://aiplatform.googleapis.com"
	if loc != "global" {
		host = "https://" + loc + "-aiplatform.googleapis.com"
	}
	return host + "/v1/projects/" + project + "/locations/" + loc + "/endpoints/openapi"
}
