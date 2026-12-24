package service

import (
	"context"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/model"
)

// Each prompt is a separate conversation. Do not send the expected answer.
func DetectChannelDegradation(ctx context.Context, sample ChannelSample) model.DegradationResult {
	result := model.DegradationResult{
		Decision: "passed",
		Checks: []model.DegradationCheck{
			{Prompt: "叮咚鸡", Expected: "大狗叫"},
			{Prompt: "ciallo", Expected: "Ciallo"},
		},
	}
	for i := range result.Checks {
		check := &result.Checks[i]
		check.Status = checkDegradationReply(ctx, sample, *check)
		// A confirmed mismatch counts even when the other request failed.
		switch check.Status {
		case "mismatch":
			result.Decision = "mismatch"
		case "request_error":
			if result.Decision == "passed" {
				result.Decision = "request_error"
			}
		}
	}
	return result
}

func checkDegradationReply(ctx context.Context, sample ChannelSample, check model.DegradationCheck) string {
	if ctx.Err() != nil {
		return "request_error"
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	text, err := sample(ctx, check.Prompt)
	if err != nil || strings.TrimSpace(text) == "" {
		return "request_error"
	}
	if strings.Contains(text, check.Expected) {
		return "passed"
	}
	return "mismatch"
}
