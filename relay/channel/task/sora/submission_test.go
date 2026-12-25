package sora

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/require"
)

func TestParseSubmissionSeparatesPublicID(t *testing.T) {
	info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public"}}
	raw := `{"id":"provider-private","task_id":"provider-private","status":"queued"}`
	id, data, response, err := new(TaskAdaptor).ParseSubmission(&http.Response{Body: io.NopCloser(strings.NewReader(raw))}, info)
	require.Nil(t, err)
	require.Equal(t, "provider-private", id)
	require.Equal(t, raw, string(data))
	body, e := common.Marshal(response)
	require.NoError(t, e)
	require.NotContains(t, string(body), "provider-private")
	require.Contains(t, string(body), `"id":"task_public"`)
	require.Contains(t, string(body), `"task_id":"task_public"`)
}
