/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
export type SystemOption = {
  key: string
  value: string
}

export type SystemOptionKey = string

export type SystemOptionsResponse = {
  success: boolean
  message: string
  data: SystemOption[]
}

export type UpdateOptionRequest = {
  key: string
  value: string | boolean | number
}

export type UpdateOptionResponse = {
  success: boolean
  message: string
}

export type SystemUpdateInfo = {
  repository: string
  current_version: string
  latest_version: string
  update_available: boolean
  can_update: boolean
  asset_name?: string
  asset_size?: number
  platform: string
  release_url?: string
  release_notes?: string
  published_at?: string
  prerelease: boolean
  estimated_completion?: number
}

export type SystemUpdateResponse = {
  success: boolean
  message: string
  data?: SystemUpdateInfo
}

export type ApplySystemUpdateRequest = {
  repository: string
  version: string
}

export type GroupCombinationCircuitBreakerStatus = {
  group: string
  status: 'healthy' | 'warning' | 'skipped'
  consecutive_failures: number
  skipped_until: number
  updated_at: number
}

export type GroupCombinationCircuitBreakerSummary = {
  failure_threshold: number
  cooldown_seconds: number
  groups: GroupCombinationCircuitBreakerStatus[]
}

export type GroupCombinationCircuitBreakersResponse = {
  success: boolean
  message: string
  data?: GroupCombinationCircuitBreakerSummary
}

export type ResetGroupCombinationCircuitBreakerResponse = {
  success: boolean
  message: string
  data?: GroupCombinationCircuitBreakerStatus
}

export type DeleteLogsResponse = {
  success: boolean
  message: string
  data?: number
}

export type SiteSettings = {
  'theme.frontend': string
  Notice: string
  SystemName: string
  Logo: string
  Footer: string
  About: string
  HomePageContent: string
  ServerAddress: string
  'legal.user_agreement': string
  'legal.privacy_policy': string
  HeaderNavModules: string
  SidebarModulesAdmin: string
}

export type AuthSettings = {
  PasswordLoginEnabled: boolean
  PasswordRegisterEnabled: boolean
  EmailVerificationEnabled: boolean
  RegisterEnabled: boolean
  EmailDomainRestrictionEnabled: boolean
  EmailAliasRestrictionEnabled: boolean
  EmailDomainWhitelist: string
  GitHubOAuthEnabled: boolean
  GitHubClientId: string
  GitHubClientSecret: string
  'discord.enabled': boolean
  'discord.client_id': string
  'discord.client_secret': string
  'oidc.enabled': boolean
  'oidc.client_id': string
  'oidc.client_secret': string
  'oidc.well_known': string
  'oidc.authorization_endpoint': string
  'oidc.token_endpoint': string
  'oidc.user_info_endpoint': string
  TelegramOAuthEnabled: boolean
  TelegramBotToken: string
  TelegramBotName: string
  LinuxDOOAuthEnabled: boolean
  LinuxDOClientId: string
  LinuxDOClientSecret: string
  LinuxDOMinimumTrustLevel: string
  WeChatAuthEnabled: boolean
  WeChatServerAddress: string
  WeChatServerToken: string
  WeChatAccountQRCodeImageURL: string
  QQAuthEnabled: boolean
  QQCallbackAddress: string
  QQCallbackAccessToken: string
  QQNumber: string
  QQAdminNumber: string
  QQNotificationGroup: string
  QQFriendLink: string
  'qq_group_change_notify_setting.group_ratio_change_enabled': boolean
  'qq_group_change_notify_setting.group_ratio_change_target': string
  'qq_group_change_notify_setting.binding_change_enabled': boolean
  'qq_group_change_notify_setting.binding_change_target': string
  'qq_group_change_notify_setting.user_usable_group_change_enabled': boolean
  'qq_group_change_notify_setting.user_usable_group_change_target': string
  'qq_group_change_notify_setting.fingerprint_mismatch_enabled': boolean
  'qq_group_change_notify_setting.fingerprint_mismatch_target': string
  'qq_group_change_notify_setting.degradation_mismatch_enabled': boolean
  'qq_group_change_notify_setting.degradation_mismatch_target': string
  TurnstileCheckEnabled: boolean
  TurnstileSiteKey: string
  TurnstileSecretKey: string
  'passkey.enabled': boolean
  'passkey.rp_display_name': string
  'passkey.rp_id': string
  'passkey.origins': string
  'passkey.allow_insecure_origin': boolean
  'passkey.user_verification': 'required' | 'preferred' | 'discouraged'
  'passkey.attachment_preference': '' | 'platform' | 'cross-platform'
}

export type ContentSettings = {
  'console_setting.api_info': string
  'console_setting.announcements': string
  'console_setting.faq': string
  'console_setting.uptime_kuma_groups': string
  'console_setting.api_info_enabled': boolean
  'console_setting.announcements_enabled': boolean
  'console_setting.faq_enabled': boolean
  'console_setting.uptime_kuma_enabled': boolean
  DataExportEnabled: boolean
  DataExportDefaultTime: string
  DataExportInterval: number
  Chats: string
  DrawingEnabled: boolean
  MjNotifyEnabled: boolean
  MjAccountFilterEnabled: boolean
  MjForwardUrlEnabled: boolean
  MjModeClearEnabled: boolean
  MjActionCheckSuccessEnabled: boolean
}

export type ModelSettings = {
  'global.pass_through_request_enabled': boolean
  'global.thinking_model_blacklist': string
  'global.chat_completions_to_responses_policy': string
  'general_setting.ping_interval_enabled': boolean
  'general_setting.ping_interval_seconds': number
  'gemini.safety_settings': string
  'gemini.version_settings': string
  'gemini.supported_imagine_models': string
  'gemini.thinking_adapter_enabled': boolean
  'gemini.thinking_adapter_budget_tokens_percentage': number
  'gemini.function_call_thought_signature_enabled': boolean
  'gemini.remove_function_response_id_enabled': boolean
  'claude.model_headers_settings': string
  'claude.default_max_tokens': string
  'claude.thinking_adapter_enabled': boolean
  'claude.thinking_adapter_budget_tokens_percentage': number
  'grok.violation_deduction_enabled': boolean
  'grok.violation_deduction_amount': number
  ModelPrice: string
  ModelRatio: string
  CacheRatio: string
  CreateCacheRatio: string
  CompletionRatio: string
  ImageRatio: string
  AudioRatio: string
  AudioCompletionRatio: string
  ExposeRatioEnabled: boolean
  'billing_setting.billing_mode': string
  'billing_setting.billing_expr': string
  'tool_price_setting.prices': string
  TopupGroupRatio: string
  GroupRatio: string
  UserUsableGroups: string
  GroupGroupRatio: string
  GroupTypes: string
  'group_ratio_setting.group_drawing_resolutions': string
  'group_ratio_setting.group_opening_hours': string
  'group_ratio_setting.subscription_model_ratios': string
  'group_ratio_setting.group_timed_ratios': string
  'group_ratio_setting.group_combinations': string
  AutoGroups: string
  AutoGroupOrderType: 'priority' | 'ratio_asc'
  DefaultUseAutoGroup: boolean
  RuleAutoGroupsEnabled: boolean
  'group_ratio_setting.group_special_usable_group': string
  'group_ratio_setting.upstream_group_ratio_bindings': string
  'channel_affinity_setting.enabled': boolean
  'channel_affinity_setting.switch_on_success': boolean
  'channel_affinity_setting.max_entries': number
  'channel_affinity_setting.default_ttl_seconds': number
  'channel_affinity_setting.auto_group_reset_seconds': number
  'channel_affinity_setting.rules': string
  'model_deployment.ionet.api_key': string
  'model_deployment.ionet.enabled': boolean
}

export type BillingSettings = {
  QuotaForNewUser: number
  PreConsumedQuota: number
  QuotaForInviter: number
  QuotaForInvitee: number
  TopUpLink: string
  'general_setting.docs_link': string
  'quota_setting.enable_free_model_pre_consume': boolean
  'quota_setting.traffic_free_mib': number
  'quota_setting.traffic_usd_per_mib': number
  QuotaPerUnit: number
  USDExchangeRate: number
  'general_setting.quota_display_type': string
  'general_setting.custom_currency_symbol': string
  'general_setting.custom_currency_exchange_rate': number
  DisplayInCurrencyEnabled: boolean
  DisplayTokenStatEnabled: boolean
  ModelPrice: string
  ModelRatio: string
  CacheRatio: string
  CreateCacheRatio: string
  CompletionRatio: string
  ImageRatio: string
  AudioRatio: string
  AudioCompletionRatio: string
  ExposeRatioEnabled: boolean
  'billing_setting.billing_mode': string
  'billing_setting.billing_expr': string
  'tool_price_setting.prices': string
  TopupGroupRatio: string
  GroupRatio: string
  UserUsableGroups: string
  GroupGroupRatio: string
  GroupTypes: string
  'group_ratio_setting.group_drawing_resolutions': string
  'group_ratio_setting.group_opening_hours': string
  'group_ratio_setting.subscription_model_ratios': string
  'group_ratio_setting.group_timed_ratios': string
  'group_ratio_setting.group_combinations': string
  AutoGroups: string
  AutoGroupOrderType: 'priority' | 'ratio_asc'
  DefaultUseAutoGroup: boolean
  RuleAutoGroupsEnabled: boolean
  GroupOverflowAtCapacityEnabled: boolean
  SessionRerouteOnTokenGroupChangeEnabled: boolean
  'group_ratio_setting.group_special_usable_group': string
  'group_ratio_setting.upstream_group_ratio_bindings': string
  PayAddress: string
  EpayId: string
  EpayKey: string
  Price: number
  MinTopUp: number
  CustomCallbackAddress: string
  PayMethods: string
  'payment_setting.amount_options': string
  'payment_setting.amount_discount': string
  StripeApiSecret: string
  StripeWebhookSecret: string
  StripePriceId: string
  StripeUnitPrice: number
  StripeMinTopUp: number
  StripePromotionCodesEnabled: boolean
  CreemApiKey: string
  CreemWebhookSecret: string
  CreemTestMode: boolean
  CreemProducts: string
  WaffoEnabled: boolean
  WaffoApiKey: string
  WaffoPrivateKey: string
  WaffoPublicCert: string
  WaffoSandboxPublicCert: string
  WaffoSandboxApiKey: string
  WaffoSandboxPrivateKey: string
  WaffoSandbox: boolean
  WaffoMerchantId: string
  WaffoCurrency: string
  WaffoUnitPrice: number
  WaffoMinTopUp: number
  WaffoNotifyUrl: string
  WaffoReturnUrl: string
  WaffoPayMethods: string
  XznPayEnabled: boolean
  XznPayGatewayURL: string
  XznPayCallbackAddress: string
  XznPayPID: string
  XznPaySignType: 'MD5' | 'RSA'
  XznPayMD5Key: string
  XznPayPrivateKey: string
  XznPayPublicKey: string
  XznPayMinTopUp: number
  XznPayMethods: string
  WaffoPancakeMerchantID: string
  WaffoPancakePrivateKey: string
  WaffoPancakeReturnURL: string
  // Bound by the operator through the catalog flow in the admin Pancake
  // section (saved via /api/option/waffo-pancake/save).
  WaffoPancakeStoreID: string
  WaffoPancakeProductID: string
  'checkin_setting.enabled': boolean
  'checkin_setting.min_quota': number
  'checkin_setting.max_quota': number
}

export type OperationsSettings = {
  RequestClientRules: string
  'relay_asset_setting.cache_mb': number
  'relay_asset_setting.cache_dir': string
  'relay_asset_setting.ttl_seconds': number
  RetryTimes: number
  DefaultCollapseSidebar: boolean
  DemoSiteEnabled: boolean
  SelfUseModeEnabled: boolean
  ChannelDisableThreshold: string
  QuotaRemindThreshold: string
  AutomaticDisableChannelEnabled: boolean
  AutomaticEnableChannelEnabled: boolean
  AutomaticDisableKeywords: string
  AutomaticDisableStatusCodes: string
  AutomaticRetryStatusCodes: string
  'monitor_setting.auto_test_channel_enabled': boolean
  'monitor_setting.auto_test_channel_minutes': number
  'monitor_setting.auto_test_channel_skip_groups': string
  SMTPServer: string
  SMTPPort: string
  SMTPAccount: string
  SMTPFrom: string
  SMTPToken: string
  SMTPSSLEnabled: boolean
  SMTPForceAuthLogin: boolean
  WorkerUrl: string
  WorkerValidKey: string
  WorkerAllowHttpImageRequestEnabled: boolean
  LogConsumeEnabled: boolean
  LogRequestDetailMode: '0' | '1' | '2'
  GitHubUpdateRepository: string
  'performance_setting.disk_cache_enabled': boolean
  'performance_setting.disk_cache_threshold_mb': number
  'performance_setting.disk_cache_max_size_mb': number
  'performance_setting.disk_cache_path': string
  'performance_setting.monitor_enabled': boolean
  'performance_setting.monitor_cpu_threshold': number
  'performance_setting.monitor_memory_threshold': number
  'performance_setting.monitor_disk_threshold': number
  'perf_metrics_setting.enabled': boolean
  'perf_metrics_setting.flush_interval': number
  'perf_metrics_setting.bucket_time': 'hour' | 'minute' | '5min' | '10min'
  'perf_metrics_setting.retention_days': number
}

export type SecuritySettings = {
  ModelRequestRateLimitEnabled: boolean
  ModelRequestRateLimitCount: number
  ModelRequestRateLimitSuccessCount: number
  ModelRequestRateLimitDurationMinutes: number
  ModelRequestRateLimitGroup: string
  RelayConcurrency: string
  CheckSensitiveEnabled: boolean
  CheckSensitiveOnPromptEnabled: boolean
  SensitiveWords: string
  'fetch_setting.enable_ssrf_protection': boolean
  'fetch_setting.allow_private_ip': boolean
  'fetch_setting.domain_filter_mode': boolean
  'fetch_setting.ip_filter_mode': boolean
  'fetch_setting.domain_list': string[]
  'fetch_setting.ip_list': string[]
  'fetch_setting.allowed_ports': number[]
  'fetch_setting.apply_ip_filter_for_domain': boolean
}

export type UpstreamChannel = {
  id: number
  name: string
  base_url: string
  status: number
  type?: number
}

export type RatioType =
  | 'model_ratio'
  | 'completion_ratio'
  | 'cache_ratio'
  | 'create_cache_ratio'
  | 'image_ratio'
  | 'audio_ratio'
  | 'audio_completion_ratio'
  | 'model_price'
  | 'billing_mode'
  | 'billing_expr'

export type RatioDifference = {
  current: number | string | null
  upstreams: Record<string, number | string | 'same'>
  confidence: Record<string, boolean>
}

export type DifferencesMap = Record<
  string,
  Partial<Record<RatioType, RatioDifference>>
>

export type UpstreamChannelsResponse = {
  success: boolean
  message: string
  data: UpstreamChannel[]
}

export type UpstreamConfig = {
  id: number
  name: string
  base_url: string
  endpoint: string
}

export type FetchUpstreamRatiosRequest = {
  upstreams: UpstreamConfig[]
  timeout: number
}

export type TestResult = {
  name: string
  status: 'success' | 'error'
  error?: string
}

export type UpstreamRatiosResponse = {
  success: boolean
  message: string
  data: {
    differences: DifferencesMap
    test_results: TestResult[]
  }
}

export type UpstreamGroupRatioBindingSourceType = 'channel' | 'provider'

export type UpstreamGroupRatioBinding = {
  source_type: UpstreamGroupRatioBindingSourceType
  source_id: number
  upstream_group: string
  offset?: number | string
  offset_expr?: string
}

export type GroupQueryItem = {
  desc: string
  ratio: number
}

export type GroupQuerySource = {
  source_type: UpstreamGroupRatioBindingSourceType
  id: number
  name: string
  type?: number
  template?: string
  interval_seconds: number
  last_check_time: number
  last_error?: string
  last_result?: Record<string, GroupQueryItem> | null
}

export type GroupQuerySourcesResponse = {
  success: boolean
  message: string
  data: GroupQuerySource[]
}

export type GroupChannelOverride = {
  priority?: number
  weight?: number
}

export type GroupBoundChannel = {
  id: number
  name: string
  status: number
  models: string[]
  overrides?: GroupChannelOverride
}

export type GroupChannelOption = GroupBoundChannel &
  Required<GroupChannelOverride>

export type ChannelGroupBindingsResponse = {
  success: boolean
  message: string
  data: Record<string, GroupBoundChannel[]>
}
