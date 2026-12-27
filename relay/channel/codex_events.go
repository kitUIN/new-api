package channel

import (
	"bytes"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

func codexHasUsage(u *dto.Usage) bool {
	return u != nil && (u.InputTokens > 0 || u.OutputTokens > 0 || u.TotalTokens > 0)
}

// Codex can report a semantic failure inside an HTTP 200 stream or a WS frame.
// Read the reset time before conversion to OpenAIError drops provider fields.
func normalizeCodexError(info *relaycommon.RelayInfo, raw []byte, e *dto.ResponsesStreamResponse, limit int) []byte {
	detail := gjson.GetBytes(raw, "error")
	if !detail.IsObject() {
		detail = gjson.GetBytes(raw, "response.error")
	}
	code := strings.TrimSpace(detail.Get("code").Str)
	if code == "" {
		code = e.Code
	}
	if e.Status < 400 || e.Status > 599 {
		for _, tag := range []string{code, detail.Get("type").Str} {
			tag = strings.ToLower(strings.TrimSpace(tag))
			switch tag {
			case "usage_limit_reached", "rate_limit_exceeded", "rate_limit_error", "insufficient_quota":
				e.Status = 429
			case "token_revoked", "token_invalidated", "token_expired":
				e.Status = 401
			case "account_deactivated", "workspace_deactivated", "organization_deactivated", "account_suspended":
				e.Status = 403
			default:
				continue
			}
			code = tag
			break
		}
	}
	if e.Status >= 400 && e.Status <= 599 {
		service.RecordCodexFailure(info, e.Status, code, detail.Raw)
		if gjson.GetBytes(raw, "status").Int() != int64(e.Status) {
			if updated, err := sjson.SetBytes(raw, "status", e.Status); err == nil && len(updated) <= limit {
				return updated
			}
		}
	}
	return raw
}

// Counters on intermediate events are cumulative. A terminal breakdown
// supersedes the snapshot, including its optional cache details.
func (o *CodexOutput) Process(info *relaycommon.RelayInfo, raw []byte, e *dto.ResponsesStreamResponse, limit int) []byte {
	switch e.Type {
	case "codex.rate_limits":
		service.ObserveCodexRateEvent(info, raw)
	case "error", "response.failed", "response.error":
		raw = normalizeCodexError(info, raw, e, limit)
	}
	o.Observe(raw, *e, limit)
	u := e.Usage
	if e.Response != nil && codexHasUsage(e.Response.Usage) {
		u = e.Response.Usage
	}
	switch e.Type {
	case "response.completed", "response.done", "response.incomplete", "response.cancelled", "response.canceled", "response.failed", "response.error", "error":
	default:
		// Some streams only report the cumulative tool counters before the
		// terminal. These are not billable without a completed image.
		if e.Response != nil && e.Response.ToolUsage != nil && e.Response.ToolUsage.ImageGen != nil &&
			info != nil && info.ChannelMeta != nil {
			info.ImageGenerationUsage = e.Response.ToolUsage.ImageGen
		}
		if u != nil {
			p := &o.progressive
			if u.InputTokens > 0 {
				p.InputTokens = u.InputTokens
			}
			if u.OutputTokens > 0 {
				p.OutputTokens = u.OutputTokens
			}
			if u.InputTokensDetails != nil {
				p.InputTokensDetails = u.InputTokensDetails
			}
			if u.OutputTokensDetails != nil {
				p.OutputTokensDetails = u.OutputTokensDetails
			}
			p.TotalTokens = max(p.TotalTokens, u.TotalTokens, p.InputTokens+p.OutputTokens)
		}
		return raw
	}
	if !codexHasUsage(u) {
		fallback := o.progressive
		u = &fallback
	} else if u.InputTokens == 0 && u.OutputTokens == 0 && o.progressive.InputTokens+o.progressive.OutputTokens == u.TotalTokens {
		// A final total alone needn't discard a matching, more precise breakdown.
		fallback := o.progressive
		u = &fallback
	}
	if e.Response == nil {
		if !isInterruptedResponse(e.Type) || !codexHasUsage(u) {
			return raw
		}
		e.Response = &dto.OpenAIResponsesResponse{}
	}
	if e.Type == "response.incomplete" && len(e.Response.Status) == 0 {
		if updated, err := sjson.SetBytes(raw, "response.status", "incomplete"); err == nil && len(updated) <= limit {
			raw = updated
		}
	}
	if e.Response.Usage != u && codexHasUsage(u) {
		e.Response.Usage = u
		usage := map[string]any{"input_tokens": u.InputTokens, "output_tokens": u.OutputTokens, "total_tokens": max(u.TotalTokens, u.InputTokens+u.OutputTokens)}
		if u.InputTokensDetails != nil {
			usage["input_tokens_details"] = u.InputTokensDetails
		}
		if u.OutputTokensDetails != nil {
			usage["output_tokens_details"] = u.OutputTokensDetails
		}
		if encoded, err := common.Marshal(usage); err == nil {
			if updated, err := sjson.SetRawBytes(raw, "response.usage", encoded); err == nil && len(updated) <= limit {
				raw = updated
			}
		}
	}
	if isInterruptedResponse(e.Type) {
		return raw
	}
	repaired := o.Restore(raw, limit)
	if !bytes.Equal(repaired, raw) {
		var items []dto.ResponsesOutput
		if common.UnmarshalJsonStr(gjson.GetBytes(repaired, "response.output").Raw, &items) == nil {
			e.Response.Output = items
		}
	}
	return repaired
}

func isInterruptedResponse(kind string) bool {
	switch kind {
	case "response.cancelled", "response.canceled", "response.failed", "response.error", "error":
		return true
	}
	return false
}

// Never retry a metered failure. Preserve the downstream error and settle once
// through the original billing session, including any temporary credit lots.
func CaptureCodexInterruption(info *relaycommon.RelayInfo, e dto.ResponsesStreamResponse) {
	if info == nil || info.ChannelMeta == nil || info.OpenAIAccountID <= 0 || !isInterruptedResponse(e.Type) || e.Response == nil || !codexHasUsage(e.Response.Usage) {
		return
	}
	info.CodexInterruptedUsage = &dto.Usage{}
	info.CodexInterruptedUsage.ApplyResponsesUsage(e.Response.Usage)
	info.ObserveResponsesOutput(e.Response)
}
