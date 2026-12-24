package constant

type ContextKey string

const (
	ContextKeyTokenCountMeta  ContextKey = "token_count_meta"
	ContextKeyPromptTokens    ContextKey = "prompt_tokens"
	ContextKeyEstimatedTokens ContextKey = "estimated_tokens"

	ContextKeyOriginalModel           ContextKey = "original_model"
	ContextKeyRequestBodyReceivedTime ContextKey = "request_body_received_time"
	ContextKeyRequestStartTime        ContextKey = "request_start_time"
	ContextKeyClientRequestBodyInfo   ContextKey = "client_request_body_info"
	ContextKeyUpstreamRequestBodyInfo ContextKey = "upstream_request_body_info"

	/* token related keys */
	ContextKeyTokenUnlimited                    ContextKey = "token_unlimited_quota"
	ContextKeyTokenKey                          ContextKey = "token_key"
	ContextKeyTokenId                           ContextKey = "token_id"
	ContextKeyTokenGroup                        ContextKey = "token_group"
	ContextKeyTokenGroupRevision                ContextKey = "token_group_revision"
	ContextKeyTokenRerouteSessions              ContextKey = "token_reroute_sessions"
	ContextKeyTokenSpecificChannelId            ContextKey = "specific_channel_id"
	ContextKeyTokenModelLimitEnabled            ContextKey = "token_model_limit_enabled"
	ContextKeyTokenModelLimit                   ContextKey = "token_model_limit"
	ContextKeyTokenCrossGroupRetry              ContextKey = "token_cross_group_retry"
	ContextKeyTokenAutoGroupMode                ContextKey = "token_auto_group_mode"
	ContextKeyTokenModelGroupCombinationEnabled ContextKey = "token_model_group_combination_enabled"
	ContextKeyTokenModelGroupCombinationGroups  ContextKey = "token_model_group_combination_groups"
	ContextKeyTokenSessionGroupFailoverEnabled  ContextKey = "token_session_group_failover_enabled"
	ContextKeyTokenSessionFailoverGroups        ContextKey = "token_session_failover_groups"
	ContextKeyTokenSessionFailoverThreshold     ContextKey = "token_session_failover_threshold"
	ContextKeySessionGroupFailover              ContextKey = "session_group_failover"

	/* channel related keys */
	ContextKeyChannelId                ContextKey = "channel_id"
	ContextKeyChannelOpenAIAccountID   ContextKey = "channel_openai_account_id"
	ContextKeyChannelConcurrency       ContextKey = "channel_concurrency_limit"
	ContextKeyChannelName              ContextKey = "channel_name"
	ContextKeyChannelCreateTime        ContextKey = "channel_create_time"
	ContextKeyChannelBaseUrl           ContextKey = "base_url"
	ContextKeyChannelType              ContextKey = "channel_type"
	ContextKeyChannelSetting           ContextKey = "channel_setting"
	ContextKeyChannelOtherSetting      ContextKey = "channel_other_setting"
	ContextKeyChannelParamOverride     ContextKey = "param_override"
	ContextKeyChannelHeaderOverride    ContextKey = "header_override"
	ContextKeyChannelOrganization      ContextKey = "channel_organization"
	ContextKeyChannelAutoBan           ContextKey = "auto_ban"
	ContextKeyChannelModelMapping      ContextKey = "model_mapping"
	ContextKeyChannelStatusCodeMapping ContextKey = "status_code_mapping"
	ContextKeyChannelIsMultiKey        ContextKey = "channel_is_multi_key"
	ContextKeyChannelMultiKeyIndex     ContextKey = "channel_multi_key_index"
	ContextKeyChannelKey               ContextKey = "channel_key"

	ContextKeyAutoGroup            ContextKey = "auto_group"
	ContextKeyAutoGroupIndex       ContextKey = "auto_group_index"
	ContextKeyAutoGroupRetryIndex  ContextKey = "auto_group_retry_index"
	ContextKeyRuleAutoGroupRuntime ContextKey = "rule_auto_group_runtime"
	ContextKeyGroupCombination     ContextKey = "group_combination"

	/* user related keys */
	ContextKeyUserId          ContextKey = "id"
	ContextKeyUserSetting     ContextKey = "user_setting"
	ContextKeyUserConcurrency ContextKey = "user_concurrency_limit"
	ContextKeyUserQuota       ContextKey = "user_quota"
	ContextKeyUserStatus      ContextKey = "user_status"
	ContextKeyUserEmail       ContextKey = "user_email"
	ContextKeyUserGroup       ContextKey = "user_group"
	ContextKeyUsingGroup      ContextKey = "group"
	ContextKeyUserName        ContextKey = "username"

	ContextKeyLocalCountTokens ContextKey = "local_count_tokens"

	ContextKeySystemPromptOverride ContextKey = "system_prompt_override"
	ContextKeyIsPlayground         ContextKey = "is_playground"

	// ContextKeyFileSourcesToCleanup stores file sources that need cleanup when request ends
	ContextKeyFileSourcesToCleanup ContextKey = "file_sources_to_cleanup"

	// ContextKeyAdminRejectReason stores an admin-only reject/block reason extracted from upstream responses.
	// It is not returned to end users, but can be persisted into consume/error logs for debugging.
	ContextKeyAdminRejectReason ContextKey = "admin_reject_reason"

	// ContextKeyLanguage stores the user's language preference for i18n
	ContextKeyLanguage ContextKey = "language"
	ContextKeyIsStream ContextKey = "is_stream"
)
