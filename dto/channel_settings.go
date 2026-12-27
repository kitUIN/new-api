package dto

import "slices"

type ChannelSettings struct {
	RequestBodyGzip            *bool  `json:"request_body_gzip,omitempty"`
	RequestBodyCompression     string `json:"request_body_compression,omitempty"`
	WebSocketPerMessageDeflate *bool  `json:"websocket_permessage_deflate,omitempty"`
	ResponsesImageURLs         bool   `json:"responses_image_urls,omitempty"`
	ForceFormat                bool   `json:"force_format,omitempty"`
	ThinkingToContent          bool   `json:"thinking_to_content,omitempty"`
	Proxy                      string `json:"proxy"`
	PassThroughBodyEnabled     bool   `json:"pass_through_body_enabled,omitempty"`
	SystemPrompt               string `json:"system_prompt,omitempty"`
	SystemPromptOverride       bool   `json:"system_prompt_override,omitempty"`
}

// Upstream WebSocket negotiation is independent of HTTP request compression.
func (s ChannelSettings) IsWebSocketDeflateEnabled() bool {
	return s.WebSocketPerMessageDeflate == nil || *s.WebSocketPerMessageDeflate
}

// GetRequestBodyCompression preserves explicit legacy gzip settings while new
// channels default to zstd. The single compression setting takes precedence.
func (s ChannelSettings) GetRequestBodyCompression() string {
	switch s.RequestBodyCompression {
	case "none", "gzip", "zstd":
		return s.RequestBodyCompression
	}
	if s.RequestBodyGzip != nil {
		if *s.RequestBodyGzip {
			return "gzip"
		}
		return "none"
	}
	return "zstd"
}

type VertexKeyType string

const (
	VertexKeyTypeJSON   VertexKeyType = "json"
	VertexKeyTypeAPIKey VertexKeyType = "api_key"
)

type AwsKeyType string

const (
	AwsKeyTypeAKSK   AwsKeyType = "ak_sk" // 默认
	AwsKeyTypeApiKey AwsKeyType = "api_key"
)

type ServiceTierMode string

const (
	ServiceTierDisabled    ServiceTierMode = "disabled"
	ServiceTierPassthrough ServiceTierMode = "passthrough"
	ServiceTierFast        ServiceTierMode = "fast"
	ServiceTierUltrafast   ServiceTierMode = "ultrafast"
)

func (mode ServiceTierMode) IsForced() bool {
	return mode == ServiceTierFast || mode == ServiceTierUltrafast
}

func (mode ServiceTierMode) Valid() bool {
	return mode == ServiceTierDisabled || mode == ServiceTierPassthrough || mode.IsForced()
}

type ServiceTierSchedule struct {
	At   int64           `json:"at"` // Unix seconds, inclusive
	Mode ServiceTierMode `json:"mode"`
}

// Resolve the one-time change on a copy. Cached channels and other in-flight
// requests must retain the schedule until their own start time is evaluated.
func (s ChannelOtherSettings) WithServiceTierAt(unix int64) ChannelOtherSettings {
	if change := s.ServiceTierSchedule; change != nil && unix >= change.At {
		s.ServiceTierMode = change.Mode
	}
	return s
}

// Explicit modes also apply to raw bodies. Keep the original passthrough
// precedence for channels saved before service_tier_mode was introduced.
func (s ChannelOtherSettings) ResolveServiceTierMode(bodyPassthrough bool) ServiceTierMode {
	if s.ServiceTierMode != "" {
		return s.ServiceTierMode
	}
	if s.AllowServiceTier || bodyPassthrough {
		return ServiceTierPassthrough
	}
	return ServiceTierDisabled
}

type ChannelOtherSettings struct {
	HideGroupConcurrency bool                       `json:"hide_group_concurrency,omitempty"`
	ClientRestrictions   *ChannelClientRestrictions `json:"client_restrictions,omitempty"`
	DisabledUserIDs      []int                      `json:"disabled_user_ids,omitempty"`
	ServiceTierMode      ServiceTierMode            `json:"service_tier_mode,omitempty"`
	ServiceTierSchedule  *ServiceTierSchedule       `json:"service_tier_schedule,omitempty"`

	DisableClaudeCode                     bool          `json:"disable_claude_code,omitempty"`
	AzureResponsesVersion                 string        `json:"azure_responses_version,omitempty"`
	SupportsResponsesWebSocket            *bool         `json:"supports_responses_websocket,omitempty"`
	UseResponsesWebSocket                 bool          `json:"use_responses_websocket,omitempty"`
	ReuseResponsesWebSocket               *bool         `json:"reuse_responses_websocket,omitempty"`
	VertexKeyType                         VertexKeyType `json:"vertex_key_type,omitempty"` // "json" or "api_key"
	OpenRouterEnterprise                  *bool         `json:"openrouter_enterprise,omitempty"`
	ClaudeBetaQuery                       bool          `json:"claude_beta_query,omitempty"`         // Claude 渠道是否强制追加 ?beta=true
	AllowServiceTier                      bool          `json:"allow_service_tier"`                  // 兼容旧版渠道开关
	AllowInferenceGeo                     bool          `json:"allow_inference_geo,omitempty"`       // 是否允许 inference_geo 透传（仅 Claude，默认过滤以满足数据驻留合规
	AllowSpeed                            bool          `json:"allow_speed,omitempty"`               // 是否允许 speed 透传（仅 Claude，默认过滤以避免意外切换推理速度模式）
	AllowSafetyIdentifier                 bool          `json:"allow_safety_identifier,omitempty"`   // 是否允许 safety_identifier 透传（默认过滤以保护用户隐私）
	DisableStore                          bool          `json:"disable_store,omitempty"`             // 是否禁用 store 透传（默认允许透传，禁用后可能导致 Codex 无法使用）
	AllowIncludeObfuscation               bool          `json:"allow_include_obfuscation,omitempty"` // 是否允许 stream_options.include_obfuscation 透传（默认过滤以避免关闭流混淆保护）
	DisableResponsesImageGenerationFilter bool          `json:"disable_responses_image_generation_tool_filter,omitempty"`
	DisableResponsesWebSearchTool         bool          `json:"disable_responses_web_search_tool,omitempty"`
	AutoTestEnabled                       *bool         `json:"auto_test_enabled,omitempty"`  // 定时自动测试：新渠道显式关闭，旧渠道未配置时保持开启
	JuiceTestEnabled                      *bool         `json:"juice_test_enabled,omitempty"` // 新渠道显式关闭，旧渠道未配置时保持开启
	AwsKeyType                            AwsKeyType    `json:"aws_key_type,omitempty"`
	UpstreamModelUpdateCheckEnabled       bool          `json:"upstream_model_update_check_enabled,omitempty"`        // 是否检测上游模型更新
	UpstreamModelUpdateAutoSyncEnabled    bool          `json:"upstream_model_update_auto_sync_enabled,omitempty"`    // 是否自动同步上游模型更新
	UpstreamModelUpdateLastCheckTime      int64         `json:"upstream_model_update_last_check_time,omitempty"`      // 上次检测时间
	UpstreamModelUpdateLastDetectedModels []string      `json:"upstream_model_update_last_detected_models,omitempty"` // 上次检测到的可加入模型
	UpstreamModelUpdateLastRemovedModels  []string      `json:"upstream_model_update_last_removed_models,omitempty"`  // 上次检测到的可删除模型
	UpstreamModelUpdateIgnoredModels      []string      `json:"upstream_model_update_ignored_models,omitempty"`       // 手动忽略的模型
	BalanceQuery                          BalanceQuery  `json:"balance_query,omitempty"`                              // 渠道余额查询配置
	GroupQuery                            GroupQuery    `json:"group_query,omitempty"`                                // 渠道上游分组查询配置
}

type ChannelProviderSettings struct {
	Sub2APIAutoLoginEnabled bool         `json:"sub2api_auto_login_enabled,omitempty"` // 是否允许 sub2api 自动登录
	Sub2APIEmail            string       `json:"sub2api_email,omitempty"`              // sub2api 登录邮箱
	Sub2APIPassword         string       `json:"sub2api_password,omitempty"`           // sub2api 登录密码
	QueryProxy              string       `json:"query_proxy,omitempty"`                // 余额和上游分组查询代理；为空时使用源渠道代理
	BalanceQuery            BalanceQuery `json:"balance_query,omitempty"`              // 供应商余额查询配置
	GroupQuery              GroupQuery   `json:"group_query,omitempty"`                // 供应商上游分组查询配置
}

func (s ChannelOtherSettings) IsUserDisabled(userID int) bool {
	return userID > 0 && slices.Contains(s.DisabledUserIDs, userID)
}

func (s *ChannelOtherSettings) IsOpenRouterEnterprise() bool {
	if s == nil || s.OpenRouterEnterprise == nil {
		return false
	}
	return *s.OpenRouterEnterprise
}

func (s *ChannelOtherSettings) IsAutoTestEnabled() bool {
	if s == nil || s.AutoTestEnabled == nil {
		return true
	}
	return *s.AutoTestEnabled
}

func (s *ChannelOtherSettings) IsJuiceTestEnabled() bool {
	if s == nil || s.JuiceTestEnabled == nil {
		return true
	}
	return *s.JuiceTestEnabled
}

func (s *ChannelOtherSettings) IsResponsesWebSocketEnabled() bool {
	// This setting describes the upstream capability. Client WebSocket access
	// stays available when false, using the SSE bridge for this channel.
	if s == nil || s.SupportsResponsesWebSocket == nil {
		return true
	}
	return *s.SupportsResponsesWebSocket
}

// Reuse defaults on for existing upstream WS channels. It does not select
// the upstream transport or change the client's WebSocket capability.
func (s *ChannelOtherSettings) IsResponsesWebSocketReuseEnabled() bool {
	return s == nil || s.ReuseResponsesWebSocket == nil || *s.ReuseResponsesWebSocket
}

type BalanceQuery struct {
	Enabled         bool                        `json:"enabled,omitempty"`
	Template        string                      `json:"template,omitempty"`
	IntervalSeconds *int                        `json:"interval_seconds,omitempty"`
	SourceChannelID int                         `json:"source_channel_id,omitempty"`
	AccessToken     string                      `json:"access_token,omitempty"`
	RefreshToken    string                      `json:"refresh_token,omitempty"`
	UserID          string                      `json:"user_id,omitempty"`
	Request         BalanceQueryRequestConfig   `json:"request,omitempty"`
	Extractor       BalanceQueryExtractorConfig `json:"extractor,omitempty"`
	LastResult      *BalanceQueryResult         `json:"last_result,omitempty"`
	LastDailyResult *BalanceQueryResult         `json:"last_daily_result,omitempty"`
	LastCheckTime   int64                       `json:"last_check_time,omitempty"`
	LastError       string                      `json:"last_error,omitempty"`
}

type BalanceQueryRequestConfig struct {
	URL     string            `json:"url,omitempty"`
	Method  string            `json:"method,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

type BalanceQueryExtractorConfig struct {
	PlanNamePath    string  `json:"plan_name_path,omitempty"`
	RemainingPath   string  `json:"remaining_path,omitempty"`
	UsedPath        string  `json:"used_path,omitempty"`
	TotalPath       string  `json:"total_path,omitempty"`
	UnitPath        string  `json:"unit_path,omitempty"`
	Unit            string  `json:"unit,omitempty"`
	Divisor         float64 `json:"divisor,omitempty"`
	SuccessPath     string  `json:"success_path,omitempty"`
	SuccessValue    string  `json:"success_value,omitempty"`
	SuccessOptional bool    `json:"success_optional,omitempty"`
	MessagePath     string  `json:"message_path,omitempty"`
}

type BalanceQueryResult struct {
	IsValid        bool    `json:"is_valid"`
	InvalidMessage string  `json:"invalid_message,omitempty"`
	PlanName       string  `json:"plan_name,omitempty"`
	Remaining      float64 `json:"remaining,omitempty"`
	Used           float64 `json:"used,omitempty"`
	Total          float64 `json:"total,omitempty"`
	Unit           string  `json:"unit,omitempty"`
	CheckedAt      int64   `json:"checked_at,omitempty"`
}

type GroupQuery struct {
	Enabled         bool                      `json:"enabled,omitempty"`
	Template        string                    `json:"template,omitempty"`
	IntervalSeconds *int                      `json:"interval_seconds,omitempty"`
	SourceChannelID int                       `json:"source_channel_id,omitempty"`
	AccessToken     string                    `json:"access_token,omitempty"`
	RefreshToken    string                    `json:"refresh_token,omitempty"`
	UserID          string                    `json:"user_id,omitempty"`
	Request         BalanceQueryRequestConfig `json:"request,omitempty"`
	Extractor       GroupQueryExtractorConfig `json:"extractor,omitempty"`
	LastResult      map[string]GroupQueryItem `json:"last_result,omitempty"`
	LastCheckTime   int64                     `json:"last_check_time,omitempty"`
	LastError       string                    `json:"last_error,omitempty"`
}

type GroupQueryExtractorConfig struct {
	DataPath        string `json:"data_path,omitempty"`
	DescPath        string `json:"desc_path,omitempty"`
	RatioPath       string `json:"ratio_path,omitempty"`
	SuccessPath     string `json:"success_path,omitempty"`
	SuccessValue    string `json:"success_value,omitempty"`
	SuccessOptional bool   `json:"success_optional,omitempty"`
	MessagePath     string `json:"message_path,omitempty"`
}

type GroupQueryItem struct {
	Desc  string  `json:"desc"`
	Ratio float64 `json:"ratio"`
}

type Sub2APIKeyGroupInfo struct {
	ID             int     `json:"id"`
	Name           string  `json:"name"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

type Sub2APIKeyItem struct {
	ID    int                  `json:"id"`
	Key   string               `json:"key"`
	Name  string               `json:"name"`
	Group *Sub2APIKeyGroupInfo `json:"group"`
}

type Sub2APIKeysResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Items    []Sub2APIKeyItem `json:"items"`
		Total    int              `json:"total"`
		Page     int              `json:"page"`
		PageSize int              `json:"page_size"`
		Pages    int              `json:"pages"`
	} `json:"data"`
}
