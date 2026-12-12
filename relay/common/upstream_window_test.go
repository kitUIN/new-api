package common

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/require"
)

func TestUpstreamWindowHeadersAndRetry(t *testing.T) {
	info := &RelayInfo{}
	for _, tt := range []struct {
		account, window string
		wantAccount     int64
		wantWindow      string
	}{
		{"42", "opaque", 42, "opaque"}, {"42", "", 42, ""}, {"42", "  ", 42, ""},
		{"", "opaque", 0, ""}, {"-1", "opaque", 0, ""}, {"wrong", "opaque", 0, ""},
	} {
		h := http.Header{}
		h["x-sub2api-account-id"] = []string{tt.account}
		if tt.window != "" {
			h.Set("X-Sub2API-7d-Window-ID", tt.window)
		}
		info.CaptureUpstreamWindowHeaders(h)
		require.Empty(t, h)
		account, window := info.UpstreamWindow()
		require.Equal(t, tt.wantAccount, account)
		require.Equal(t, tt.wantWindow, window)
		info.MarkUpstreamRequestStart()
		account, window = info.UpstreamWindow()
		require.Zero(t, account)
		require.Empty(t, window)
	}
}

func TestUpstreamWindowCompletionOnly(t *testing.T) {
	info := &RelayInfo{}
	for _, tt := range []struct {
		kind, meta, want string
		accountID        int64
	}{
		{"response.created", `{"account_id":7,"seven_day_window_id":"preview"}`, "", 0},
		{"response.completed", `{"account_id":7,"seven_day_window_id":"A"}`, "A", 7},
		{"response.done", `{"account_id":9}`, "", 9},
		{"response.done", `{"account_id":7,"seven_day_window_id":"B"}`, "B", 7},
		{"response.completed", `{"account_id":"bad","seven_day_window_id":"B"}`, "", 0},
	} {
		data := []byte(`{"type":"` + tt.kind + `","response":{"id":"r","usage":{"total_tokens":3}},"sub2api":` + tt.meta + `,"custom":9007199254740993}`)
		var event dto.ResponsesStreamResponse
		require.NoError(t, common.Unmarshal(data, &event))
		info.CaptureUpstreamWindowEvent(event)
		account, window := info.UpstreamWindow()
		require.Equal(t, tt.want, window)
		require.Equal(t, tt.accountID, account)
		out, err := StripUpstreamWindowEvent(data, event)
		require.NoError(t, err)
		require.NotContains(t, string(out), "sub2api")
		require.Contains(t, string(out), "9007199254740993")
	}
}
