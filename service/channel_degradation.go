package service

import (
	"context"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/model"
)

const maxDegradationReplyRunes = 1000

// Each prompt is a separate conversation. Do not send the expected answer.
func DetectChannelDegradation(ctx context.Context, sample ChannelSample) model.DegradationResult {
	result := model.DegradationResult{
		Decision: "passed",
		Checks: []model.DegradationCheck{
			{Prompt: "叮咚鸡", Expected: "大狗叫"},
			{Prompt: "ciallo", Expected: "(∠・ω< )"},
		},
	}
	for i := range result.Checks {
		check := &result.Checks[i]
		checkDegradationReply(ctx, sample, check)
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

func checkDegradationReply(ctx context.Context, sample ChannelSample, check *model.DegradationCheck) {
	check.Status = "request_error"
	if ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	text, err := sample(ctx, check.Prompt)
	if ctx.Err() != nil || err != nil || strings.TrimSpace(text) == "" {
		return
	}
	if strings.Contains(text, check.Expected) {
		check.Status = "passed"
	} else {
		check.Status = "mismatch"
	}
	runes := 0
	for i := range text {
		if runes == maxDegradationReplyRunes {
			check.Reply = strings.Clone(text[:i])
			check.Truncated = true
			return
		}
		runes++
	}
	check.Reply = text
}
