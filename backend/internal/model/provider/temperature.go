package provider

import (
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"context"
	"iter"
)

// temperatureLLM copies LLMSettings.Temperature onto req.Config when the
// request does not already set one. ADK reads sampling from the request;
// the hand-rolled clients used to keep it on the model.
type temperatureLLM struct {
	inner       adkmodel.LLM
	temperature float64
}

func withTemperature(inner adkmodel.LLM, temperature float64) adkmodel.LLM {
	return &temperatureLLM{inner: inner, temperature: temperature}
}

func (t *temperatureLLM) Name() string { return t.inner.Name() }

func (t *temperatureLLM) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	if t.temperature != 0 && req != nil {
		if req.Config == nil {
			req.Config = &genai.GenerateContentConfig{}
		}
		if req.Config.Temperature == nil {
			v := float32(t.temperature)
			req.Config.Temperature = &v
		}
	}
	return t.inner.GenerateContent(ctx, req, stream)
}

// omitTemperatureLLM clears a request temperature before the inner model
// builds the provider body. GPT-5.6 Luna rejects the parameter. Other
// model ids keep the temperature on the request.
type omitTemperatureLLM struct {
	inner adkmodel.LLM
}

func omitRequestTemperature(inner adkmodel.LLM) adkmodel.LLM {
	return &omitTemperatureLLM{inner: inner}
}

func (o *omitTemperatureLLM) Name() string { return o.inner.Name() }

func (o *omitTemperatureLLM) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	if req != nil && req.Config != nil {
		req.Config.Temperature = nil
	}
	return o.inner.GenerateContent(ctx, req, stream)
}
