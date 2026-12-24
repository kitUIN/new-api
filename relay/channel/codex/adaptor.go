package codex

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

type Adaptor struct {
}

func (a *Adaptor) ConvertGeminiRequest(c *gin.Context, info *relaycommon.RelayInfo, request *dto.GeminiChatRequest) (any, error) {
	return nil, errors.New("codex channel: endpoint not supported")
}

func (a *Adaptor) ConvertClaudeRequest(*gin.Context, *relaycommon.RelayInfo, *dto.ClaudeRequest) (any, error) {
	return nil, errors.New("codex channel: /v1/messages endpoint not supported")
}

func (a *Adaptor) ConvertAudioRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.AudioRequest) (io.Reader, error) {
	return nil, errors.New("codex channel: endpoint not supported")
}

func (a *Adaptor) ConvertImageRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.ImageRequest) (any, error) {
	return nil, errors.New("codex channel: endpoint not supported")
}

func (a *Adaptor) Init(info *relaycommon.RelayInfo) {
}

func (a *Adaptor) ConvertOpenAIRequest(c *gin.Context, info *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) (any, error) {
	return nil, errors.New("codex channel: /v1/chat/completions endpoint not supported")
}

func (a *Adaptor) ConvertRerankRequest(c *gin.Context, relayMode int, request dto.RerankRequest) (any, error) {
	return nil, errors.New("codex channel: /v1/rerank endpoint not supported")
}

func (a *Adaptor) ConvertEmbeddingRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.EmbeddingRequest) (any, error) {
	return nil, errors.New("codex channel: /v1/embeddings endpoint not supported")
}

func applyChannelSystemPrompt(info *relaycommon.RelayInfo, request *dto.OpenAIResponsesRequest) error {
	if info == nil || info.ChannelMeta == nil {
		return nil
	}
	prompt := info.ChannelSetting.SystemPrompt
	if prompt == "" || (len(request.Instructions) > 0 && !info.ChannelSetting.SystemPromptOverride) {
		return nil
	}
	if common.UsesTurnScopedResponsesInstructions(request.Model) {
		if info.RelayFormat == types.RelayFormatOpenAI || info.RelayFormat == types.RelayFormatClaude {
			return nil
		}
		message, err := common.Marshal(map[string]string{"role": "developer", "content": prompt})
		if err != nil {
			return err
		}
		items := []json.RawMessage{message}
		if len(request.Input) > 0 && common.GetJsonType(request.Input) != "null" {
			original, err := dto.ResponsesInputItems(request.Input)
			if err != nil {
				return err
			}
			items = append(items, original...)
		}
		request.Input, err = common.Marshal(items)
		return err
	}
	var existing string
	if len(request.Instructions) > 0 && common.Unmarshal(request.Instructions, &existing) == nil {
		if existing = strings.TrimSpace(existing); existing != "" {
			prompt += "\n" + existing
		}
	}
	var err error
	request.Instructions, err = common.Marshal(prompt)
	return err
}

func (a *Adaptor) ConvertOpenAIResponsesRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.OpenAIResponsesRequest) (any, error) {
	isCompact := info != nil && info.RelayMode == relayconstant.RelayModeResponsesCompact
	if err := applyChannelSystemPrompt(info, &request); err != nil {
		return nil, err
	}
	// Inspect the client's store flag before Codex forces it to false.
	if err := prefixOpenCodeReplayInstructions(c, info, &request); err != nil {
		return nil, err
	}
	// The Codex backend accepts prompt_cache_key but not prompt_cache_retention.
	request.PromptCacheRetention = nil
	// Current Codex sends base instructions in input. Keep the legacy default
	// for manually configured channels and the separate compact endpoint.
	managed := info != nil && info.ChannelMeta != nil && info.OpenAIAccountID > 0
	if len(request.Instructions) == 0 && (!managed || isCompact) {
		request.Instructions = json.RawMessage(`""`)
	}

	if err := request.NormalizeAstraAudio(); err != nil {
		return nil, err
	}
	openai.ApplyResponsesReasoning(info, &request, "", false)

	if isCompact {
		return request, nil
	}
	// codex: store must be false
	request.Store = json.RawMessage("false")
	// rm max_output_tokens
	request.MaxOutputTokens = nil
	request.Temperature = nil
	return request, nil
}

func (a *Adaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (any, error) {
	httpResponses := info.RelayMode == relayconstant.RelayModeResponses && !channel.UseResponsesWebSocket(info)
	if info.OpenAIAccountID > 0 && (httpResponses || info.RelayMode == relayconstant.RelayModeResponsesCompact) {
		return channel.DoCodexAccountHTTP(a, c, info, requestBody)
	}
	return channel.DoApiRequest(a, c, info, requestBody)
}

func (a *Adaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (usage any, err *types.NewAPIError) {
	if info.RelayMode != relayconstant.RelayModeResponses && info.RelayMode != relayconstant.RelayModeResponsesCompact {
		return nil, types.NewError(errors.New("codex channel: endpoint not supported"), types.ErrorCodeInvalidRequest)
	}

	if info.RelayMode == relayconstant.RelayModeResponsesCompact {
		return openai.OaiResponsesCompactionHandler(c, info, resp)
	}

	if info.IsStream {
		return openai.OaiResponsesStreamHandler(c, info, resp)
	}
	return openai.OaiResponsesHandler(c, info, resp)
}

func (a *Adaptor) GetModelList() []string {
	return ModelList
}

func (a *Adaptor) GetChannelName() string {
	return ChannelName
}

func (a *Adaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {
	if info.RelayMode == relayconstant.RelayModeAlphaSearch {
		path := "/backend-api/codex/alpha/search"
		if _, query, ok := strings.Cut(info.RequestURLPath, "?"); ok {
			path += "?" + query
		}
		return relaycommon.GetFullRequestURL(info.ChannelBaseUrl, path, info.ChannelType), nil
	}
	if info.RelayMode != relayconstant.RelayModeResponses && info.RelayMode != relayconstant.RelayModeResponsesCompact {
		return "", errors.New("codex channel: only /v1/responses, /v1/responses/compact and /v1/alpha/search are supported")
	}
	path := "/backend-api/codex/responses"
	if info.RelayMode == relayconstant.RelayModeResponsesCompact {
		path = "/backend-api/codex/responses/compact"
	}
	return relaycommon.GetFullRequestURL(info.ChannelBaseUrl, path, info.ChannelType), nil
}

func (a *Adaptor) SetupRequestHeader(c *gin.Context, req *http.Header, info *relaycommon.RelayInfo) error {
	channel.SetupApiRequestHeader(info, c, req)

	key := strings.TrimSpace(info.ApiKey)
	if !strings.HasPrefix(key, "{") {
		return errors.New("codex channel: key must be a JSON object")
	}

	oauthKey, err := ParseOAuthKey(key)
	if err != nil {
		return err
	}

	accessToken := strings.TrimSpace(oauthKey.AccessToken)
	accountID := strings.TrimSpace(oauthKey.AccountID)

	if accessToken == "" {
		return errors.New("codex channel: access_token is required")
	}
	if accountID == "" {
		return errors.New("codex channel: account_id is required")
	}

	req.Set("Authorization", "Bearer "+accessToken)
	req.Set("chatgpt-account-id", accountID)

	if info.OpenAIAccountID == 0 && req.Get("OpenAI-Beta") == "" {
		req.Set("OpenAI-Beta", "responses=experimental")
	}
	if req.Get("originator") == "" {
		req.Set("originator", "codex_cli_rs")
	}

	// chatgpt.com/backend-api/codex/responses is strict about Content-Type.
	// Clients may omit it or include parameters like `application/json; charset=utf-8`,
	// which can be rejected by the upstream. Force the exact media type.
	req.Set("Content-Type", "application/json")
	if info.OpenAIAccountID > 0 && info.RelayMode == relayconstant.RelayModeResponsesCompact {
		req.Set("Accept", "application/json")
	} else if info.IsStream || (info.OpenAIAccountID > 0 && info.RelayMode == relayconstant.RelayModeResponses) {
		req.Set("Accept", "text/event-stream")
	} else if req.Get("Accept") == "" {
		req.Set("Accept", "application/json")
	}

	return nil
}
