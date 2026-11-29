package relay

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestModerationRelay(t *testing.T) {
	service.InitHttpClient()
	logConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() { common.LogConsumeEnabled = logConsume })

	var img bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	require.NoError(t, encoder.Encode(&img, image.NewGray(image.Rect(0, 0, 64, 64))))
	inlineImage := `{"type":"image_url","image_url":{"url":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(img.Bytes()) + `"}}`
	const remoteImage = `{"type":"image_url","image_url":{"url":"https://example.com/image.png"}}`
	const result = `[{"flagged":false,"categories":{"violence":false},"category_scores":{"violence":0.01},"category_applied_input_types":{"violence":["image"]}}]`
	const model = "omni-moderation-latest"
	for _, tc := range []struct {
		name, input, text string
		images            int
		settings          dto.ChannelSettings
	}{
		{name: "text", input: `"hello"`, text: "hello"},
		{name: "batch text", input: `["hello","world"]`, text: "hello\nworld"},
		{name: "remote image", input: `[` + remoteImage + `]`, images: 1},
		{name: "inline image", input: `[` + inlineImage + `]`, images: 1},
		{name: "pass-through inline image", input: `[` + inlineImage + `]`, images: 1, settings: dto.ChannelSettings{PassThroughBodyEnabled: true, RequestBodyCompression: "gzip"}},
		{name: "mixed input with chat settings", input: `[{"type":"text","text":"hello"},` + remoteImage + `,` + inlineImage + `]`, text: "hello", images: 2, settings: dto.ChannelSettings{SystemPrompt: "chat only", ForceFormat: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"model":"` + model + `","input":` + tc.input + `}`
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/moderations" {
					http.NotFound(w, r)
					return
				}
				if encoding := r.Header.Get("Content-Encoding"); encoding != "" {
					http.Error(w, "expected plain JSON, got "+encoding, http.StatusBadRequest)
					return
				}
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if !assert.JSONEq(t, body, string(data)) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"modr-test","model":"`+model+`","results":`+result+`}`)
			}))
			defer upstream.Close()
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/moderations", strings.NewReader(body))
			ctx.Request.Header.Set("Content-Type", "application/json")
			defer common.CleanupBodyStorage(ctx)
			common.SetContextKey(ctx, constant.ContextKeyChannelType, constant.ChannelTypeOpenAI)
			common.SetContextKey(ctx, constant.ContextKeyChannelBaseUrl, upstream.URL)
			common.SetContextKey(ctx, constant.ContextKeyOriginalModel, model)
			common.SetContextKey(ctx, constant.ContextKeyChannelSetting, tc.settings)
			request, err := helper.GetAndValidateRequest(ctx, types.RelayFormatOpenAI)
			require.NoError(t, err)
			meta := request.GetTokenCountMeta()
			require.Equal(t, tc.text, meta.CombineText)
			require.Len(t, meta.Files, tc.images)
			info := relaycommon.GenRelayInfoOpenAI(ctx, request)
			info.IsChannelTest = true
			require.Nil(t, TextHelper(ctx, info))
			require.Equal(t, http.StatusOK, recorder.Code)
			require.JSONEq(t, result, gjson.Get(recorder.Body.String(), "results").Raw)
		})
	}
}
