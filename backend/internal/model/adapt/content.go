package adapt

import (
	"strings"

	adkmodel "google.golang.org/adk/v2/model"
)

func systemInstructionText(req *adkmodel.LLMRequest) string {
	if req == nil || req.Config == nil || req.Config.SystemInstruction == nil {
		return ""
	}
	var b strings.Builder
	for _, p := range req.Config.SystemInstruction.Parts {
		if p != nil && p.Text != "" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func joinText(parts []string) string {
	return strings.Join(parts, "\n\n")
}

// requestTemperature reads the sampling temperature on req.Config.
// A nil pointer omits the field. A pointer to 0 sends 0.
func requestTemperature(req *adkmodel.LLMRequest) (float64, bool) {
	if req == nil || req.Config == nil || req.Config.Temperature == nil {
		return 0, false
	}
	return float64(*req.Config.Temperature), true
}
