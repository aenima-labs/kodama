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

// requestTemperature reads the sampling temperature the factory decorator
// writes onto req.Config. Zero and a nil config mean omit the field.
func requestTemperature(req *adkmodel.LLMRequest) (float64, bool) {
	if req == nil || req.Config == nil || req.Config.Temperature == nil {
		return 0, false
	}
	t := float64(*req.Config.Temperature)
	if t == 0 {
		return 0, false
	}
	return t, true
}
