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
		valid           bool
	}{
		{"42", "opaque", true}, {"42", "", false}, {"", "opaque", false}, {"-1", "opaque", false}, {"wrong", "opaque", false},
	} {
		h := http.Header{}
		h["x-sub2api-account-id"] = []string{tt.account}
		h.Set("X-Sub2API-7d-Window-ID", tt.window)
		info.CaptureUpstreamWindowHeaders(h)
		require.Empty(t, h)
		account, window := info.UpstreamWindow()
		if tt.valid {
			require.EqualValues(t, 42, account)
			require.Equal(t, "opaque", window)
			info.MarkUpstreamRequestStart()
			account, window = info.UpstreamWindow()
		}
		require.Zero(t, account)
		require.Empty(t, window)
	}
}

func TestUpstreamWindowCompletionOnly(t *testing.T) {
	info := &RelayInfo{}
	for _, tt := range []struct{ kind, meta, want string }{
		{"response.created", `{"account_id":7,"seven_day_window_id":"preview"}`, ""},
		{"response.completed", `{"account_id":7,"seven_day_window_id":"A"}`, "A"},
		{"response.done", `{"account_id":7}`, ""},
		{"response.done", `{"account_id":7,"seven_day_window_id":"B"}`, "B"},
		{"response.completed", `{"account_id":"bad","seven_day_window_id":"B"}`, ""},
	} {
		data := []byte(`{"type":"` + tt.kind + `","response":{"id":"r","usage":{"total_tokens":3}},"sub2api":` + tt.meta + `,"custom":9007199254740993}`)
		var event dto.ResponsesStreamResponse
		require.NoError(t, common.Unmarshal(data, &event))
		info.CaptureUpstreamWindowEvent(event)
		account, window := info.UpstreamWindow()
		require.Equal(t, tt.want, window)
		require.Equal(t, tt.want != "", account == 7)
		out, err := StripUpstreamWindowEvent(data, event)
		require.NoError(t, err)
		require.NotContains(t, string(out), "sub2api")
		require.Contains(t, string(out), "9007199254740993")
	}
}
