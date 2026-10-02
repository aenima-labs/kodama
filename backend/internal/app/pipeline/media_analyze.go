package pipeline

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/queue"
	"github.com/nats-io/nats.go/jetstream"
)

const mediaAnalyzePrompt = `Look at this image from a person's life story. Reply with JSON only:
{"caption":"one short sentence of what is visible","people":"who appears, or empty","place":"where if obvious, or empty","time":"when/era if obvious, or empty","readable":true}
If the image is blank, corrupt, or has nothing personal to say, set readable to false and leave the other fields empty.`

// MediaAnalysis is the draft understanding written onto a staging batch.
type MediaAnalysis struct {
	Status  string              `json:"status"` // ready | skipped
	Reason  string              `json:"reason,omitempty"`
	Nudge   bool                `json:"nudge"`
	Summary string              `json:"summary,omitempty"`
	Items   []MediaAnalysisItem `json:"items,omitempty"`
}

// MediaAnalysisItem is the per-file draft.
type MediaAnalysisItem struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	Caption  string `json:"caption,omitempty"`
	People   string `json:"people,omitempty"`
	Place    string `json:"place,omitempty"`
	Time     string `json:"time,omitempty"`
	Nudge    bool   `json:"nudge"`
}

type visionReply struct {
	Caption  string `json:"caption"`
	People   string `json:"people"`
	Place    string `json:"place"`
	Time     string `json:"time"`
	Readable bool   `json:"readable"`
}

// RunMediaAnalyzeConsumer processes memorome.maintain.media jobs.
func RunMediaAnalyzeConsumer(ctx context.Context, js jetstream.JetStream, cfg *config.Config, db *data.DB, memoromeRoot string) error {
	cons, err := js.Consumer(ctx, queue.MaintainStream, queue.MediaConsumer)
	if err != nil {
		return fmt.Errorf("get media-analyze consumer: %w", err)
	}
	slog.Info("media analyze consumer running")

	msgCtx, err := cons.Messages()
	if err != nil {
		return fmt.Errorf("messages iter media-analyze: %w", err)
	}
	defer msgCtx.Stop()

	store := data.NewFilesystemMediaStagingStore(db, memoromeRoot)
	presences := data.NewPresenceRepo(db)

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		msg, err := msgCtx.Next()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			slog.Warn("media analyze: next message error", "err", err)
			time.Sleep(time.Second)
			continue
		}

		var payload struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(msg.Data(), &payload); err != nil || payload.ID == "" {
			slog.Warn("media analyze: invalid payload")
			_ = msg.Ack()
			continue
		}

		handleCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		err = AnalyzeStagingBatch(handleCtx, cfg, store, presences, payload.ID)
		cancel()
		if err != nil {
			slog.Warn("media analyze: handler error", "id", payload.ID, "err", err)
			_ = msg.Nak()
			continue
		}
		_ = msg.Ack()
	}
}

// AnalyzeStagingBatch drafts an understanding of staged photos. Videos are
// noted without a pixel pass. Hosted OpenAI/Gemini do vision; local Ollama
// and Anthropic skip.
func AnalyzeStagingBatch(ctx context.Context, cfg *config.Config, store *data.FilesystemMediaStagingStore, presences data.PresenceStore, batchID string) error {
	batch, err := store.GetByID(ctx, batchID)
	if err != nil {
		return err
	}
	if batch.Status == data.StagingStatusCommitted || batch.Status == data.StagingStatusCancelled {
		return nil
	}

	slug, err := presences.GetSlug(ctx, batch.PresenceID)
	if err != nil || slug == "" {
		return fmt.Errorf("media analyze: slug: %w", err)
	}

	vision := visionEnabled(cfg)
	out := MediaAnalysis{Status: data.StagingStatusReady}
	if !vision {
		out.Status = data.StagingStatusSkipped
		out.Reason = "no_vision_provider"
		out.Nudge = true
		out.Summary = skipSummary(batch)
		for _, it := range batch.Items {
			out.Items = append(out.Items, MediaAnalysisItem{
				ID:       it.ID,
				Filename: it.Filename,
				Nudge:    true,
			})
		}
		raw, _ := json.Marshal(out)
		return store.SetAnalysis(ctx, batchID, out.Status, string(raw))
	}

	var captions []string
	anyReadable := false
	for _, it := range batch.Items {
		item := MediaAnalysisItem{ID: it.ID, Filename: it.Filename}
		if data.IsVideoMIME(it.MimeType) {
			item.Caption = "video"
			item.Nudge = true
			anyReadable = true
			out.Items = append(out.Items, item)
			continue
		}
		if !data.IsImageMIME(it.MimeType) {
			item.Nudge = false
			out.Items = append(out.Items, item)
			continue
		}
		abs := store.AbsPathForItem(slug, it)
		body, err := os.ReadFile(abs)
		if err != nil {
			slog.Warn("media analyze: read item", "path", abs, "err", err)
			out.Items = append(out.Items, item)
			continue
		}
		reply, err := captionImage(ctx, cfg, it.MimeType, body)
		if err != nil {
			slog.Warn("media analyze: vision", "file", it.Filename, "err", err)
			item.Nudge = true
			anyReadable = true
			out.Items = append(out.Items, item)
			continue
		}
		if reply.Readable && strings.TrimSpace(reply.Caption) != "" {
			item.Caption = strings.TrimSpace(reply.Caption)
			item.People = strings.TrimSpace(reply.People)
			item.Place = strings.TrimSpace(reply.Place)
			item.Time = strings.TrimSpace(reply.Time)
			item.Nudge = true
			anyReadable = true
			captions = append(captions, item.Caption)
		}
		out.Items = append(out.Items, item)
	}

	out.Nudge = anyReadable
	if len(captions) > 0 {
		out.Summary = strings.Join(captions, " ")
	} else if anyReadable {
		out.Summary = skipSummary(batch)
	}
	raw, _ := json.Marshal(out)
	return store.SetAnalysis(ctx, batchID, out.Status, string(raw))
}

func skipSummary(batch data.MediaStagingBatch) string {
	names := make([]string, 0, len(batch.Items))
	for _, it := range batch.Items {
		names = append(names, it.Filename)
	}
	if len(names) == 0 {
		return "The donor is adding photos or videos."
	}
	return "Files: " + strings.Join(names, ", ")
}

func visionEnabled(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	p := strings.ToLower(strings.TrimSpace(cfg.Models.LLMProvider))
	switch p {
	case "openai":
		return cfg.Models.OpenAIAPIKey != ""
	case "gemini":
		return cfg.Models.GeminiProject != ""
	default:
		return false
	}
}

func captionImage(ctx context.Context, cfg *config.Config, mimeType string, content []byte) (visionReply, error) {
	url, model, apiKey, chatPath, err := visionEndpoint(ctx, cfg)
	if err != nil {
		return visionReply{}, err
	}
	if url == "" {
		return visionReply{}, fmt.Errorf("no vision endpoint")
	}
	dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(content)
	payload := map[string]any{
		"model": model,
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "text", "text": mediaAnalyzePrompt},
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": dataURL}},
				},
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return visionReply{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return visionReply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	client := &http.Client{Timeout: 45 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return visionReply{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return visionReply{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return visionReply{}, fmt.Errorf("vision http %d: %s", resp.StatusCode, chatPath)
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return visionReply{}, err
	}
	if len(envelope.Choices) == 0 {
		return visionReply{}, fmt.Errorf("vision: empty choices")
	}
	text := strings.TrimSpace(envelope.Choices[0].Message.Content)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	var reply visionReply
	if err := json.Unmarshal([]byte(text), &reply); err != nil {
		// Model sometimes returns a bare caption.
		reply.Caption = text
		reply.Readable = text != ""
	}
	return reply, nil
}

func visionEndpoint(ctx context.Context, cfg *config.Config) (url, model, apiKey, chatPath string, err error) {
	p := strings.ToLower(strings.TrimSpace(cfg.Models.LLMProvider))
	switch p {
	case "openai":
		base := cfg.Models.OpenAIBaseURL
		if base == "" {
			base = "https://api.openai.com"
		}
		model = cfg.Models.OpenAIModel
		if model == "" {
			model = "gpt-4o-mini"
		}
		return strings.TrimRight(base, "/") + "/v1/chat/completions", model, cfg.Models.OpenAIAPIKey, "/v1/chat/completions", nil
	case "gemini":
		token, tokenErr := provider.GeminiAccessToken(ctx)
		if tokenErr != nil {
			return "", "", "", "", tokenErr
		}
		model = provider.GeminiWireModel(provider.GeminiModelID(cfg))
		return provider.GeminiOpenAIBase(cfg) + "/chat/completions", model, token, "/chat/completions", nil
	default:
		return "", "", "", "", nil
	}
}
