package constant

import "time"

var StreamingTimeout int
var DifyDebug bool
var MaxFileDownloadMB int
var StreamScannerMaxBufferMB int
var ForceStreamOption bool
var CountToken bool
var GetMediaToken bool
var GetMediaTokenNotStream bool
var UpdateTask bool
var MaxRequestBodyMB int
var ResponsesWebSocketMaxMessageMB = 64
var ResponsesWebSocketFirstFrameTimeoutSeconds = 60

var AzureDefaultAPIVersion string
var NotifyLimitCount int
var NotificationLimitDurationMinute int
var GenerateDefaultToken bool
var ErrorLogEnabled bool
var TaskQueryLimit int
var TaskTimeoutMinutes int

// temporary variable for sora patch, will be removed in future
var TaskPricePatches []string

// TrustedRedirectDomains is a list of trusted domains for redirect URL validation.
// Domains support subdomain matching (e.g., "example.com" matches "sub.example.com").
var TrustedRedirectDomains []string

const ResponsesWebSocketLimitHeader = "X-Codex-Websocket-Max-Message-Bytes"
const ResponsesLiteHeader = "X-OpenAI-Internal-Codex-Responses-Lite"
const ResponsesLiteMetadataKey = "ws_request_header_x_openai_internal_codex_responses_lite"

func ResponsesWebSocketMessageLimit() int64 {
	mb := ResponsesWebSocketMaxMessageMB
	if mb < 1 || mb > 256 {
		mb = 64
	}
	return int64(mb) << 20
}

func ResponsesWebSocketFirstFrameTimeout() time.Duration {
	seconds := ResponsesWebSocketFirstFrameTimeoutSeconds
	if seconds < 1 || seconds > 300 {
		seconds = 60
	}
	return time.Duration(seconds) * time.Second
}
