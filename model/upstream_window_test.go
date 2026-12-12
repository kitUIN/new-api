package model

import (
	"context"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/require"
)

func TestUpstreamWindowSettlement(t *testing.T) {
	for _, mode := range []string{"local", "redis"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "redis" {
				setupRelayRedis(t, `{"user_default":1}`)
			} else {
				truncateTables(t)
			}
			c, info := relayRequest(42, "default")
			info.ChannelMeta = &relaycommon.ChannelMeta{ChannelBaseUrl: "https://user:pass@Upstream.example:443/Tenant/?secret=token#frag"}
			require.Nil(t, BeginRequestLog(c, info, nil))
			h := http.Header{}
			h.Set("X-Sub2API-Account-ID", "7")
			h.Set("X-Sub2API-7d-Window-ID", "Opaque-123")
			info.CaptureUpstreamWindowHeaders(h)
			RecordConsumeLog(c, 42, RecordConsumeLogParams{Quota: 5, PromptTokens: 20, CompletionTokens: 3, RelayInfo: info})
			FinishRequestLog(c, info, nil)
			if mode == "redis" {
				require.NoError(t, flushRelayEvents(context.Background(), false))
			}
			var logs []Log
			require.NoError(t, LOG_DB.Find(&logs).Error)
			require.Len(t, logs, 1)
			require.Equal(t, NewUpstreamWindow("wss://upstream.example/Tenant", 7, "Opaque-123"), logs[0].UpstreamWindow)
			encoded, err := common.Marshal(logs)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), "Opaque-123")
			require.NotContains(t, string(encoded), "upstream.example")
		})
	}
}
