package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChatPromptCacheKeyScope(t *testing.T) {
	info := &relaycommon.RelayInfo{UserId: 11, TokenId: 22, ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI}}
	req := &dto.GeneralOpenAIRequest{Model: "gpt-6.3-astra", Messages: []dto.Message{
		{Role: "developer", Content: "base"}, {Role: "user", Content: "one"},
	}}
	key := withChatPromptCacheKey(info, req).PromptCacheKey
	require.Regexp(t, `^compat_cc_[a-f0-9]{32}$`, key)
	require.Empty(t, req.PromptCacheKey, "must not change the request used on retry")
	for _, channel := range []int{constant.ChannelTypeOpenAI, constant.ChannelTypeAzure, constant.ChannelTypeCodex} {
		info.ChannelType = channel
		require.Equal(t, key, withChatPromptCacheKey(info, req).PromptCacheKey)
	}
	info.UserId++
	require.NotEqual(t, key, withChatPromptCacheKey(info, req).PromptCacheKey)
	info.UserId--
	info.TokenId++
	require.NotEqual(t, key, withChatPromptCacheKey(info, req).PromptCacheKey)
	info.TokenId--
	req.Messages[1].Content = "two"
	require.NotEqual(t, key, withChatPromptCacheKey(info, req).PromptCacheKey)
	req.Messages[1].Content = "one"
	req.Messages[0].Content = "another project"
	require.NotEqual(t, key, withChatPromptCacheKey(info, req).PromptCacheKey)
	req.PromptCacheKey = "explicit"
	require.Same(t, req, withChatPromptCacheKey(info, req))
	req.PromptCacheKey = ""
	info.ChannelType = constant.ChannelTypeOpenRouter
	require.Same(t, req, withChatPromptCacheKey(info, req))
	info.ChannelType = constant.ChannelTypeOpenAI
	info.UserId = 0
	require.Same(t, req, withChatPromptCacheKey(info, req))
	info.UserId = 11
	req.Model = "gpt-6.1-sol"
	require.Same(t, req, withChatPromptCacheKey(info, req))
	req.Model = "gpt-7"
	req.Messages[0].Role = "assistant"
	require.Same(t, req, withChatPromptCacheKey(info, req))
}

func TestChatPromptPrefixHTTP(t *testing.T) {
	service.InitHttpClient()
	payloads := make(chan []byte, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/responses", r.URL.Path)
		payload, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		payloads <- payload
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"resp_1","object":"response","output":[],"usage":{"input_tokens":9,"output_tokens":2,"total_tokens":11,"input_tokens_details":{"cached_tokens":3}}}`)
	}))
	defer upstream.Close()
	capture := func(req *dto.GeneralOpenAIRequest, override map[string]any) gjson.Result {
		t.Helper()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		info := relaycommon.GenRelayInfoOpenAI(c, req)
		info.UserId, info.TokenId = 11, 22
		info.ChannelMeta = &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeOpenAI, ChannelBaseUrl: upstream.URL,
			ApiKey: "test", UpstreamModelName: req.Model, ParamOverride: override}
		adaptor := &openai.Adaptor{}
		adaptor.Init(info)
		usage, apiErr := chatCompletionsViaResponses(c, info, adaptor, req)
		require.Nil(t, apiErr)
		require.Equal(t, 3, usage.PromptTokensDetails.CachedTokens)
		return gjson.ParseBytes(<-payloads)
	}
	for _, model := range []string{"gpt-6.2-sol", "gpt-6.3-astra", "provider/GPT_6.4_SOL", "gpt-6.10-sol", "gpt-7"} {
		req := &dto.GeneralOpenAIRequest{Model: model, Messages: []dto.Message{
			{Role: "system", Content: "base"}, {Role: "user", Content: "one"},
		}}
		first := capture(req, nil)
		req.Messages = append(req.Messages, dto.Message{Role: "assistant", Content: "answer"},
			dto.Message{Role: "system", Content: "later"}, dto.Message{Role: "user", Content: "two"})
		next := capture(req, nil)
		require.NotEmpty(t, first.Get("prompt_cache_key").Str, model)
		require.Equal(t, first.Get("prompt_cache_key").Str, next.Get("prompt_cache_key").Str, model)
		require.Equal(t, first.Get("input").Value(), next.Get("input").Value().([]any)[:2], model)
		require.Equal(t, "developer", next.Get("input.3.role").Str, model)
		require.False(t, next.Get("instructions").Exists(), model)
	}
	req := &dto.GeneralOpenAIRequest{Model: "gpt-6.3-astra", Messages: []dto.Message{{Role: "user", Content: "one"}}}
	deleted := capture(req, map[string]any{"operations": []any{map[string]any{"mode": "delete", "path": "prompt_cache_key"}}})
	require.False(t, deleted.Get("prompt_cache_key").Exists())
	req.PromptCacheKey, req.PromptCacheRetention = "client", []byte(`"24h"`)
	explicit := capture(req, nil)
	require.Equal(t, "client", explicit.Get("prompt_cache_key").Str)
	require.Equal(t, "24h", explicit.Get("prompt_cache_retention").Str)
}
