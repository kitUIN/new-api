package common

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/tidwall/sjson"
)

// The streamed HTTP bridge reads upstream frames concurrently with settlement.
// Account attribution survives a missing 7d window, but never a retry or round change.
func (info *RelayInfo) setUpstreamWindow(accountID int64, windowID string) {
	info.upstreamTimingMu.Lock()
	defer info.upstreamTimingMu.Unlock()
	info.upstreamAccountID, info.upstreamWindowID = 0, ""
	if accountID <= 0 {
		return
	}
	info.upstreamAccountID = accountID
	if len(windowID) <= 512 && strings.TrimSpace(windowID) != "" && utf8.ValidString(windowID) && !strings.ContainsRune(windowID, 0) {
		info.upstreamWindowID = windowID
	}
}

func (info *RelayInfo) SetLocalOpenAIWindow(id string) {
	info.setUpstreamWindow(int64(info.OpenAIAccountID), id)
}

func (info *RelayInfo) UpstreamWindow() (int64, string) {
	info.upstreamTimingMu.Lock()
	defer info.upstreamTimingMu.Unlock()
	return info.upstreamAccountID, info.upstreamWindowID
}

func (info *RelayInfo) CaptureUpstreamWindowHeaders(h http.Header) {
	// Some transports don't canonicalize header names. Remove all variants
	// before downstream adapters copy headers, and reject ambiguous pairs.
	var accounts, windows []string
	for name, values := range h {
		switch {
		case strings.EqualFold(name, "X-Sub2API-Account-ID"):
			accounts = append(accounts, values...)
		case strings.EqualFold(name, "X-Sub2API-7d-Window-ID"):
			windows = append(windows, values...)
		default:
			continue
		}
		delete(h, name)
	}
	var accountID int64
	var windowID string
	if len(accounts) == 1 {
		if id, err := strconv.ParseInt(accounts[0], 10, 64); err == nil {
			accountID = id
		}
	}
	if len(windows) == 1 {
		windowID = windows[0]
	}
	if info.ChannelMeta == nil || info.OpenAIAccountID == 0 {
		info.setUpstreamWindow(accountID, windowID)
	}
}

func (info *RelayInfo) CaptureUpstreamWindowEvent(event dto.ResponsesStreamResponse) {
	if info == nil || (info.ChannelMeta != nil && info.OpenAIAccountID > 0) || (event.Type != "response.completed" && event.Type != "response.done") {
		return
	}
	var meta struct {
		AccountID int64  `json:"account_id"`
		WindowID  string `json:"seven_day_window_id"`
	}
	if event.Response == nil || event.Response.ID == "" || event.Response.Usage == nil || len(event.Sub2API) == 0 || common.Unmarshal(event.Sub2API, &meta) != nil {
		info.setUpstreamWindow(0, "")
		return
	}
	info.setUpstreamWindow(meta.AccountID, meta.WindowID)
}

// Preserve unknown fields and large numbers while removing private metadata.
func StripUpstreamWindowEvent(data []byte, event dto.ResponsesStreamResponse) ([]byte, error) {
	if len(event.Sub2API) == 0 {
		return data, nil
	}
	return sjson.DeleteBytes(data, "sub2api")
}
