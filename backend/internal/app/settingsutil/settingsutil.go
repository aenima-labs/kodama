package settingsutil

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/aenimalabs/kodama/internal/config"
	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/aenimalabs/kodama/internal/model/provider"
	"github.com/aenimalabs/kodama/internal/prompts"
)

// Complete resolves empty model fields, then validates. Prompt versions must
// exist in the catalog when cat is non-nil; otherwise only factory v1 is allowed.
//
// A document written before a prompt existed (recall_reader) has no pin for
// it; Complete pins that prompt's newest version, or factory v1 without a
// catalog, so cloning an old document brings the new prompt along.
func Complete(ctx context.Context, cfg *config.Config, cat *catalog.Store, doc provider.SettingsDocument) (provider.SettingsDocument, error) {
	if err := pinAddedPrompts(ctx, cat, &doc.Prompts); err != nil {
		return doc, err
	}
	opts := provider.Options(ctx, cfg)
	doc = provider.ResolveDocument(cfg, opts, doc)
	if err := provider.ValidateComplete(doc, opts); err != nil {
		return doc, err
	}
	if cat != nil {
		if err := cat.PromptVersionsExist(ctx, doc.Prompts.Map()); err != nil {
			return doc, err
		}
		return doc, nil
	}
	for name, version := range doc.Prompts.Map() {
		if err := prompts.CheckName(name); err != nil {
			return doc, err
		}
		if version != 1 {
			return doc, fmt.Errorf("sqlite-only deployments only have factory prompt v1 (%s=%d)", name, version)
		}
	}
	return doc, nil
}

// addedPrompts are the prompts a stored settings document may predate.
var addedPrompts = []string{prompts.RecallReader}

func pinAddedPrompts(ctx context.Context, cat *catalog.Store, pins *provider.PromptPins) error {
	m := pins.Map()
	changed := false
	for _, name := range addedPrompts {
		if m[name] > 0 {
			continue
		}
		version := 1
		if cat != nil {
			latest, err := cat.LatestPrompt(ctx, name)
			if err != nil {
				return fmt.Errorf("pin %s: %w", name, err)
			}
			version = latest.Version
		}
		m[name] = version
		changed = true
	}
	if changed {
		*pins = provider.PinsFromMap(m)
	}
	return nil
}

// DefaultDocument fills deployment defaults and the latest (or factory) prompt pins.
func DefaultDocument(ctx context.Context, cfg *config.Config, cat *catalog.Store) (provider.SettingsDocument, error) {
	pins := map[string]int{
		prompts.Friend: 1, prompts.Interviewer: 1, prompts.SchemaDefault: 1, prompts.RecallReader: 1,
	}
	if cat != nil {
		latest, err := cat.LatestPromptPins(ctx)
		if err != nil {
			return provider.SettingsDocument{}, err
		}
		pins = latest
	}
	doc := provider.SettingsDocument{Prompts: provider.PinsFromMap(pins)}
	return Complete(ctx, cfg, cat, doc)
}

func Marshal(doc provider.SettingsDocument) (string, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func Unmarshal(raw []byte) (provider.SettingsDocument, error) {
	var doc provider.SettingsDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return provider.SettingsDocument{}, fmt.Errorf("settings document: %w", err)
	}
	return doc, nil
}

func ModelsJSON(doc provider.SettingsDocument) (string, error) {
	raw, err := json.Marshal(doc.Models)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// DocumentFromLegacy builds a complete settings document from the old
// presences.settings JSON plus prompt version pins.
func DocumentFromLegacy(ctx context.Context, cfg *config.Config, cat *catalog.Store, settingsJSON string, pins map[string]int) (string, error) {
	var models provider.ProfileSettings
	if settingsJSON != "" {
		if err := json.Unmarshal([]byte(settingsJSON), &models); err != nil {
			return "", fmt.Errorf("legacy settings JSON: %w", err)
		}
	}
	if pins == nil {
		pins = map[string]int{}
	}
	for _, name := range prompts.Names {
		if pins[name] < 1 {
			pins[name] = 1
		}
	}
	doc := provider.SettingsDocument{Models: models, Prompts: provider.PinsFromMap(pins)}
	completed, err := Complete(ctx, cfg, cat, doc)
	if err != nil {
		return "", err
	}
	return Marshal(completed)
}

// BackfillCatalog copies legacy catalog blobs into resolved presence_settings rows.
func BackfillCatalog(ctx context.Context, cfg *config.Config, cat *catalog.Store) error {
	if cat == nil {
		return nil
	}
	return cat.BackfillLegacySettings(ctx, func(settingsJSON string, pins map[string]int) (string, error) {
		return DocumentFromLegacy(ctx, cfg, cat, settingsJSON, pins)
	})
}

func FactoryBodies() map[string]string {
	out := make(map[string]string, len(prompts.Names))
	for _, name := range prompts.Names {
		out[name] = prompts.Factory(name)
	}
	return out
}
