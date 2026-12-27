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
import { z } from 'zod'
import {
  concurrencyFormValue,
  concurrencyLimitSchema,
} from '@/lib/relay-concurrency'
import {
  CHANNEL_STATUS,
  ERROR_MESSAGES,
  MODEL_FETCHABLE_TYPES,
} from '../constants'
import {
  serviceTierModeSchema,
  type AddChannelRequest,
  type BalanceQueryConfig,
  type Channel,
  type ChannelClientAccess,
  type ChannelRequestBodyCompression,
  type ChannelServiceTierMode,
  type GroupQueryConfig,
  type ProviderRow,
} from '../types'

// ============================================================================
// Form Validation Schema
// ============================================================================

const clientAccessSchema = z.enum(['unrestricted', 'deny', 'allow_only'])
const disabledUserIdsSchema = z.array(z.number().int().positive())
const requestBodyCompressionSchema = z.enum(['none', 'gzip', 'zstd'])
const storedTierSchedule = z.object({
  at: z.number().int().positive().max(253402271999),
  mode: serviceTierModeSchema,
})

// The channel editor uses the same UTC+8 wall clock as timed pricing.
function tierSwitchTime(seconds: number): string {
  return new Date((seconds + 8 * 3600) * 1000).toISOString().slice(0, 19)
}

function tierSwitchTimestamp(input: string): number {
  const full = input.length === 16 ? `${input}:00` : input
  const seconds = Date.parse(`${full}+08:00`) / 1000
  if (!Number.isFinite(seconds) || tierSwitchTime(seconds) !== full) return NaN
  return seconds
}

function parseRequestBodyCompression(
  value: unknown,
  legacyGzip?: unknown
): ChannelRequestBodyCompression {
  const result = requestBodyCompressionSchema.safeParse(value)
  if (result.success) return result.data
  if (legacyGzip === true) return 'gzip'
  if (legacyGzip === false) return 'none'
  return 'zstd'
}

function parseClientAccess(value: unknown): ChannelClientAccess {
  const result = clientAccessSchema.safeParse(value)
  return result.success ? result.data : 'unrestricted'
}

export const BALANCE_QUERY_NEWAPI_TEMPLATE = {
  request: {
    url: '{{baseUrl}}/api/user/self',
    method: 'GET',
    headers: {
      'Content-Type': 'application/json',
      Authorization: 'Bearer {{accessToken}}',
      'User-Agent': 'cc-switch/1.0',
      'New-Api-User': '{{userId}}',
    },
  },
  extractor: {
    plan_name_path: 'data.group',
    remaining_path: 'data.quota',
    used_path: 'data.used_quota',
    total_path: '',
    unit_path: '',
    unit: 'USD',
    divisor: 1,
    success_path: 'success',
    success_value: 'true',
    success_optional: false,
    message_path: 'message',
  },
} as const

export const BALANCE_QUERY_SUB2API_TEMPLATE = {
  request: {
    url: '{{baseUrl}}/api/v1/auth/me?timezone=Asia%2FShanghai',
    method: 'GET',
    headers: {
      Authorization: 'Bearer {{accessToken}}',
    },
  },
  extractor: {
    plan_name_path: '',
    remaining_path: 'data.balance',
    used_path: '',
    total_path: 'data.total_recharged',
    unit_path: '',
    unit: 'USD',
    divisor: 1,
    success_path: 'code',
    success_value: '0',
    success_optional: false,
    message_path: 'message',
  },
} as const

export const BALANCE_QUERY_TEMPLATES = {
  newapi: BALANCE_QUERY_NEWAPI_TEMPLATE,
  sub2api: BALANCE_QUERY_SUB2API_TEMPLATE,
} as const

export type BalanceQueryTemplateKey = keyof typeof BALANCE_QUERY_TEMPLATES

export function normalizeBalanceQueryTemplate(
  template: string | null | undefined
): string {
  const normalized = String(template || '')
    .trim()
    .toLowerCase()

  if (
    normalized === '' ||
    normalized === 'newapi' ||
    normalized === 'new_api' ||
    normalized === 'new-api'
  ) {
    return 'newapi'
  }

  if (
    normalized === 'sub2api' ||
    normalized === 'sub2_api' ||
    normalized === 'sub2-api' ||
    normalized === 'subapi' ||
    normalized === 'sub_api' ||
    normalized === 'sub-api'
  ) {
    return 'sub2api'
  }

  return normalized
}

export function getBalanceQueryTemplateKey(
  template: string | null | undefined
): BalanceQueryTemplateKey {
  return normalizeBalanceQueryTemplate(template) === 'sub2api'
    ? 'sub2api'
    : 'newapi'
}

export const GROUP_QUERY_NEWAPI_TEMPLATE = {
  request: {
    url: '{{baseUrl}}/api/user/self/groups',
    method: 'GET',
    headers: {
      'Content-Type': 'application/json',
      Authorization: 'Bearer {{accessToken}}',
      'User-Agent': 'cc-switch/1.0',
      'New-Api-User': '{{userId}}',
    },
  },
  extractor: {
    data_path: 'data',
    desc_path: 'desc',
    ratio_path: 'ratio',
    success_path: 'success',
    success_value: 'true',
    success_optional: false,
    message_path: 'message',
  },
} as const

export const GROUP_QUERY_SUB2API_TEMPLATE = {
  request: {
    url: '{{baseUrl}}/api/v1/groups/available?timezone=Asia%2FShanghai',
    method: 'GET',
    headers: {
      Authorization: 'Bearer {{accessToken}}',
    },
  },
  extractor: {
    data_path: 'data',
    desc_path: 'description',
    ratio_path: 'rate_multiplier',
    success_path: 'code',
    success_value: '0',
    success_optional: false,
    message_path: 'message',
  },
} as const

export const GROUP_QUERY_TEMPLATES = {
  newapi: GROUP_QUERY_NEWAPI_TEMPLATE,
  sub2api: GROUP_QUERY_SUB2API_TEMPLATE,
} as const

function parseOptionalJson(value: string | undefined): unknown {
  if (!value?.trim()) return undefined
  return JSON.parse(value)
}

function isJsonObjectValue(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isOptionalJsonObject(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    return parsed === undefined || isJsonObjectValue(parsed)
  } catch {
    return false
  }
}

function isOptionalJsonRecord(value: string | undefined): boolean {
  return isOptionalJsonObject(value)
}

function isOptionalModelMapping(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    if (parsed === undefined) return true
    if (!isJsonObjectValue(parsed)) return false
    return Object.values(parsed).every((item) => typeof item === 'string')
  } catch {
    return false
  }
}

function isOptionalStatusCodeMapping(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    if (parsed === undefined) return true
    if (!isJsonObjectValue(parsed)) return false
    return Object.entries(parsed).every(([from, to]) => {
      const fromCode = Number(from)
      const toCode = Number(to)
      return (
        Number.isInteger(fromCode) &&
        Number.isInteger(toCode) &&
        fromCode >= 100 &&
        fromCode <= 599 &&
        toCode >= 100 &&
        toCode <= 599
      )
    })
  } catch {
    return false
  }
}

function isCodexCredential(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    if (parsed === undefined) return true
    return (
      isJsonObjectValue(parsed) &&
      typeof parsed.access_token === 'string' &&
      parsed.access_token.trim().length > 0 &&
      typeof parsed.account_id === 'string' &&
      parsed.account_id.trim().length > 0
    )
  } catch {
    return false
  }
}

function isVertexJsonKey(value: string | undefined): boolean {
  try {
    const parsed = parseOptionalJson(value)
    if (parsed === undefined) return true
    if (Array.isArray(parsed)) {
      return parsed.every((item) => isJsonObjectValue(item))
    }
    return isJsonObjectValue(parsed)
  } catch {
    return false
  }
}

function addRequiredIssue(
  ctx: z.RefinementCtx,
  path: string,
  message: string
): void {
  ctx.addIssue({
    code: z.ZodIssueCode.custom,
    path: [path],
    message,
  })
}

export const channelFormSchema = z
  .object({
    name: z.string().min(1, ERROR_MESSAGES.REQUIRED_NAME),
    provider_id: z.number().optional(),
    type: z.number().min(0, ERROR_MESSAGES.REQUIRED_TYPE),
    base_url: z.string().optional(),
    key: z.string(),
    openai_organization: z.string().optional(),
    models: z.string().min(1, ERROR_MESSAGES.REQUIRED_MODELS),
    model_mapping: z
      .string()
      .optional()
      .refine(
        isOptionalModelMapping,
        'Model mapping must be a JSON object with string values'
      ),
    priority: z.number().optional(),
    weight: z.number().optional(),
    concurrency_limit: concurrencyLimitSchema.nullable(),
    hide_group_concurrency: z.boolean().optional(),
    test_model: z.string().optional(),
    auto_ban: z.number().optional(),
    auto_test_enabled: z.boolean().optional(),
    disabled_user_ids: disabledUserIdsSchema,
    codex_access: clientAccessSchema.optional(),
    claude_code_access: clientAccessSchema.optional(),
    status: z.number(),
    status_code_mapping: z
      .string()
      .optional()
      .refine(
        isOptionalStatusCodeMapping,
        'Status code mapping must use valid HTTP status codes'
      ),
    tag: z.string().optional(),
    remark: z
      .string()
      .max(255, 'Remark must be less than 255 characters')
      .optional(),
    setting: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    param_override: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    header_override: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    settings: z
      .string()
      .optional()
      .refine(isOptionalJsonObject, ERROR_MESSAGES.INVALID_JSON),
    other: z.string().optional(),
    // Multi-key options (not sent to backend directly)
    multi_key_mode: z.enum(['single', 'batch', 'multi_to_single']).optional(),
    multi_key_type: z.enum(['random', 'polling']).optional(),
    batch_add_set_key_prefix_2_name: z.boolean().optional(),
    key_mode: z.enum(['append', 'replace']).optional(), // For editing multi-key channels
    // Channel extra settings (stored in setting JSON, not sent directly)
    request_body_compression: requestBodyCompressionSchema.optional(),
    websocket_permessage_deflate: z.boolean().optional(),
    responses_image_urls: z.boolean().optional(),
    force_format: z.boolean().optional(),
    thinking_to_content: z.boolean().optional(),
    proxy: z.string().optional(),
    pass_through_body_enabled: z.boolean().optional(),
    system_prompt: z.string().optional(),
    system_prompt_override: z.boolean().optional(),
    // Type-specific settings (stored in settings JSON)
    is_enterprise_account: z.boolean().optional(), // OpenRouter specific
    vertex_key_type: z.enum(['json', 'api_key']).optional(), // Vertex AI specific
    aws_key_type: z.enum(['ak_sk', 'api_key']).optional(), // AWS specific
    azure_responses_version: z.string().optional(), // Azure specific
    supports_responses_websocket: z.boolean().optional(), // Responses WebSocket capability
    use_responses_websocket: z.boolean().optional(),
    reuse_responses_websocket: z.boolean().optional(),
    // Field passthrough controls (stored in settings JSON)
    service_tier_mode: serviceTierModeSchema.optional(),
    service_tier_schedule: z
      .object({ at: z.string(), mode: serviceTierModeSchema })
      .nullish(),
    disable_store: z.boolean().optional(), // OpenAI only
    allow_safety_identifier: z.boolean().optional(), // OpenAI only
    allow_include_obfuscation: z.boolean().optional(), // OpenAI: include usage obfuscation
    responses_image_generation_tool_filter_enabled: z.boolean().optional(), // OpenAI/Codex Responses
    responses_web_search_tool_enabled: z.boolean().optional(), // OpenAI/Codex Responses
    allow_inference_geo: z.boolean().optional(), // OpenAI/Anthropic: inference geography
    allow_speed: z.boolean().optional(), // Anthropic: speed mode control
    claude_beta_query: z.boolean().optional(), // Anthropic: beta query passthrough
    // Upstream model update settings (stored in settings JSON)
    upstream_model_update_check_enabled: z.boolean().optional(),
    upstream_model_update_auto_sync_enabled: z.boolean().optional(),
    upstream_model_update_ignored_models: z.string().optional(),
    // Balance query settings (stored in settings JSON)
    balance_query_enabled: z.boolean().optional(),
    balance_query_template: z.string().optional(),
    balance_query_interval_seconds: z.number().optional(),
    balance_query_source_channel_id: z.number().optional(),
    balance_query_access_token: z.string().optional(),
    balance_query_refresh_token: z.string().optional(),
    balance_query_user_id: z.string().optional(),
    balance_query_request_url: z.string().optional(),
    balance_query_request_method: z.string().optional(),
    balance_query_request_headers: z
      .string()
      .optional()
      .refine(
        isOptionalJsonRecord,
        'Balance query headers must be a JSON object'
      ),
    balance_query_request_body: z.string().optional(),
    balance_query_plan_name_path: z.string().optional(),
    balance_query_remaining_path: z.string().optional(),
    balance_query_used_path: z.string().optional(),
    balance_query_total_path: z.string().optional(),
    balance_query_unit_path: z.string().optional(),
    balance_query_unit: z.string().optional(),
    balance_query_divisor: z.number().optional(),
    balance_query_success_path: z.string().optional(),
    balance_query_success_value: z.string().optional(),
    balance_query_success_optional: z.boolean().optional(),
    balance_query_message_path: z.string().optional(),
    balance_query_last_check_time: z.number().optional(),
    balance_query_last_result: z.unknown().optional(),
    balance_query_last_error: z.string().optional(),
    // Group query settings (stored in settings JSON)
    group_query_enabled: z.boolean().optional(),
    group_query_template: z.string().optional(),
    group_query_interval_seconds: z.number().optional(),
    group_query_source_channel_id: z.number().optional(),
    group_query_access_token: z.string().optional(),
    group_query_refresh_token: z.string().optional(),
    group_query_user_id: z.string().optional(),
    group_query_request_url: z.string().optional(),
    group_query_request_method: z.string().optional(),
    group_query_request_headers: z
      .string()
      .optional()
      .refine(
        isOptionalJsonRecord,
        'Group query headers must be a JSON object'
      ),
    group_query_request_body: z.string().optional(),
    group_query_data_path: z.string().optional(),
    group_query_desc_path: z.string().optional(),
    group_query_ratio_path: z.string().optional(),
    group_query_success_path: z.string().optional(),
    group_query_success_value: z.string().optional(),
    group_query_success_optional: z.boolean().optional(),
    group_query_message_path: z.string().optional(),
    group_query_last_check_time: z.number().optional(),
    group_query_last_result: z.unknown().optional(),
    group_query_last_error: z.string().optional(),
  })
  .superRefine((data, ctx) => {
    if (data.service_tier_schedule && [1, 14, 57].includes(data.type)) {
      const at = tierSwitchTimestamp(data.service_tier_schedule.at)
      if (!Number.isFinite(at) || at * 1000 <= Date.now()) {
        ctx.addIssue({
          code: 'custom',
          path: ['service_tier_schedule', 'at'],
          message: 'Choose a future switch time.',
        })
      }
    }

    if ([3, 8, 36, 45].includes(data.type) && !data.base_url?.trim()) {
      addRequiredIssue(
        ctx,
        'base_url',
        'Base URL is required for this channel type'
      )
    }

    if ([3, 18, 21, 39, 41, 49].includes(data.type) && !data.other?.trim()) {
      addRequiredIssue(
        ctx,
        'other',
        'This channel type requires additional configuration'
      )
    }

    if (data.type === 57) {
      if (data.multi_key_mode && data.multi_key_mode !== 'single') {
        addRequiredIssue(
          ctx,
          'multi_key_mode',
          'Codex channels do not support batch creation'
        )
      }
      if (data.key?.trim() && !isCodexCredential(data.key)) {
        addRequiredIssue(
          ctx,
          'key',
          'Codex credential must be a JSON object with access_token and account_id'
        )
      }
    }

    if (
      data.type === 41 &&
      data.vertex_key_type === 'json' &&
      data.key?.trim() &&
      !isVertexJsonKey(data.key)
    ) {
      addRequiredIssue(
        ctx,
        'key',
        'Vertex AI service account key must be valid JSON'
      )
    }

    if (
      data.type === 41 &&
      data.vertex_key_type === 'api_key' &&
      data.multi_key_mode &&
      data.multi_key_mode !== 'single'
    ) {
      addRequiredIssue(
        ctx,
        'multi_key_mode',
        'Vertex AI API Key mode does not support batch creation'
      )
    }
  })

export type ChannelFormValues = z.infer<typeof channelFormSchema>

// ============================================================================
// Default Form Values
// ============================================================================

export const CHANNEL_FORM_DEFAULT_VALUES: ChannelFormValues = {
  name: '',
  provider_id: 0,
  type: 1,
  base_url: '',
  key: '',
  openai_organization: '',
  models: '',
  model_mapping: '',
  priority: 0,
  weight: 0,
  concurrency_limit: null,
  hide_group_concurrency: false,
  test_model: '',
  auto_ban: 1,
  auto_test_enabled: false,
  disabled_user_ids: [],
  codex_access: 'unrestricted',
  claude_code_access: 'unrestricted',
  status: CHANNEL_STATUS.ENABLED,
  status_code_mapping: '',
  tag: '',
  remark: '',
  setting: '',
  param_override: '',
  header_override: '',
  settings: '{"juice_test_enabled":false}',
  other: '',
  multi_key_mode: 'single',
  multi_key_type: 'random',
  batch_add_set_key_prefix_2_name: false,
  key_mode: 'append',
  // Channel extra settings
  request_body_compression: 'zstd',
  websocket_permessage_deflate: true,
  responses_image_urls: false,
  force_format: false,
  thinking_to_content: false,
  proxy: '',
  pass_through_body_enabled: false,
  system_prompt: '',
  system_prompt_override: false,
  // Type-specific settings
  is_enterprise_account: false,
  vertex_key_type: 'json',
  aws_key_type: 'ak_sk',
  azure_responses_version: '',
  supports_responses_websocket: true,
  use_responses_websocket: false,
  reuse_responses_websocket: true,
  // Field passthrough controls
  service_tier_mode: 'disabled',
  service_tier_schedule: null,
  disable_store: false,
  allow_safety_identifier: false,
  allow_include_obfuscation: false,
  responses_image_generation_tool_filter_enabled: true,
  responses_web_search_tool_enabled: true,
  allow_inference_geo: false,
  allow_speed: false,
  claude_beta_query: false,
  upstream_model_update_check_enabled: false,
  upstream_model_update_auto_sync_enabled: false,
  upstream_model_update_ignored_models: '',
  balance_query_enabled: false,
  balance_query_template: 'newapi',
  balance_query_interval_seconds: 300,
  balance_query_source_channel_id: 0,
  balance_query_access_token: '',
  balance_query_refresh_token: '',
  balance_query_user_id: '',
  balance_query_request_url: BALANCE_QUERY_NEWAPI_TEMPLATE.request.url,
  balance_query_request_method: BALANCE_QUERY_NEWAPI_TEMPLATE.request.method,
  balance_query_request_headers: JSON.stringify(
    BALANCE_QUERY_NEWAPI_TEMPLATE.request.headers,
    null,
    2
  ),
  balance_query_request_body: '',
  balance_query_plan_name_path:
    BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.plan_name_path,
  balance_query_remaining_path:
    BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.remaining_path,
  balance_query_used_path: BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.used_path,
  balance_query_total_path: BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.total_path,
  balance_query_unit_path: BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.unit_path,
  balance_query_unit: BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.unit,
  balance_query_divisor: BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.divisor,
  balance_query_success_path:
    BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.success_path,
  balance_query_success_value:
    BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.success_value,
  balance_query_success_optional:
    BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.success_optional,
  balance_query_message_path:
    BALANCE_QUERY_NEWAPI_TEMPLATE.extractor.message_path,
  balance_query_last_check_time: 0,
  balance_query_last_result: null,
  balance_query_last_error: '',
  group_query_enabled: false,
  group_query_template: 'newapi',
  group_query_interval_seconds: 300,
  group_query_source_channel_id: 0,
  group_query_access_token: '',
  group_query_refresh_token: '',
  group_query_user_id: '',
  group_query_request_url: GROUP_QUERY_NEWAPI_TEMPLATE.request.url,
  group_query_request_method: GROUP_QUERY_NEWAPI_TEMPLATE.request.method,
  group_query_request_headers: JSON.stringify(
    GROUP_QUERY_NEWAPI_TEMPLATE.request.headers,
    null,
    2
  ),
  group_query_request_body: '',
  group_query_data_path: GROUP_QUERY_NEWAPI_TEMPLATE.extractor.data_path,
  group_query_desc_path: GROUP_QUERY_NEWAPI_TEMPLATE.extractor.desc_path,
  group_query_ratio_path: GROUP_QUERY_NEWAPI_TEMPLATE.extractor.ratio_path,
  group_query_success_path: GROUP_QUERY_NEWAPI_TEMPLATE.extractor.success_path,
  group_query_success_value:
    GROUP_QUERY_NEWAPI_TEMPLATE.extractor.success_value,
  group_query_success_optional:
    GROUP_QUERY_NEWAPI_TEMPLATE.extractor.success_optional,
  group_query_message_path: GROUP_QUERY_NEWAPI_TEMPLATE.extractor.message_path,
  group_query_last_check_time: 0,
  group_query_last_result: null,
  group_query_last_error: '',
}

function parseSettingsObject(
  settings: string | undefined
): Record<string, unknown> {
  if (!settings?.trim()) return {}
  try {
    const parsed = JSON.parse(settings)
    if (isJsonObjectValue(parsed)) {
      return parsed
    }
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to parse channel settings:', error)
  }
  return {}
}

function stringifyHeaders(
  headers: unknown,
  fallback: Record<string, string>
): string {
  return JSON.stringify(
    isJsonObjectValue(headers) ? headers : fallback,
    null,
    2
  )
}

function normalizeInterval(value: unknown, fallback = 300): number {
  const numeric = Number(value)
  if (!Number.isFinite(numeric)) return fallback
  return Math.max(0, Math.round(numeric))
}

function normalizeSourceChannelId(value: unknown): number {
  const numeric = Number(value)
  if (!Number.isFinite(numeric) || numeric <= 0) return 0
  return Math.round(numeric)
}

function getBalanceQueryFormDefaults(
  balanceQuery: BalanceQueryConfig | undefined
) {
  const templateName = normalizeBalanceQueryTemplate(balanceQuery?.template)
  const templateKey = getBalanceQueryTemplateKey(templateName)
  const template = BALANCE_QUERY_TEMPLATES[templateKey]
  const request = balanceQuery?.request || {}
  const extractor = balanceQuery?.extractor || {}

  return {
    balance_query_enabled: balanceQuery?.enabled === true,
    balance_query_template: templateName,
    balance_query_interval_seconds: normalizeInterval(
      balanceQuery?.interval_seconds
    ),
    balance_query_source_channel_id: normalizeSourceChannelId(
      balanceQuery?.source_channel_id
    ),
    balance_query_access_token: balanceQuery?.access_token || '',
    balance_query_refresh_token: balanceQuery?.refresh_token || '',
    balance_query_user_id: balanceQuery?.user_id || '',
    balance_query_request_url: request.url || template.request.url,
    balance_query_request_method: request.method || template.request.method,
    balance_query_request_headers: stringifyHeaders(
      request.headers,
      template.request.headers
    ),
    balance_query_request_body: request.body || '',
    balance_query_plan_name_path:
      extractor.plan_name_path || template.extractor.plan_name_path,
    balance_query_remaining_path:
      extractor.remaining_path || template.extractor.remaining_path,
    balance_query_used_path:
      extractor.used_path || template.extractor.used_path,
    balance_query_total_path:
      extractor.total_path || template.extractor.total_path,
    balance_query_unit_path:
      extractor.unit_path || template.extractor.unit_path,
    balance_query_unit: extractor.unit || template.extractor.unit,
    balance_query_divisor:
      typeof extractor.divisor === 'number'
        ? extractor.divisor
        : template.extractor.divisor,
    balance_query_success_path:
      extractor.success_path || template.extractor.success_path,
    balance_query_success_value:
      extractor.success_value || template.extractor.success_value,
    balance_query_success_optional:
      typeof extractor.success_optional === 'boolean'
        ? extractor.success_optional
        : template.extractor.success_optional,
    balance_query_message_path:
      extractor.message_path || template.extractor.message_path,
    balance_query_last_check_time: Number(balanceQuery?.last_check_time) || 0,
    balance_query_last_result: balanceQuery?.last_result || null,
    balance_query_last_error: balanceQuery?.last_error || '',
  }
}

function getGroupQueryFormDefaults(groupQuery: GroupQueryConfig | undefined) {
  const template =
    GROUP_QUERY_TEMPLATES[
      groupQuery?.template as keyof typeof GROUP_QUERY_TEMPLATES
    ] || GROUP_QUERY_NEWAPI_TEMPLATE
  const request = groupQuery?.request || {}
  const extractor = groupQuery?.extractor || {}

  return {
    group_query_enabled: groupQuery?.enabled === true,
    group_query_template: groupQuery?.template || 'newapi',
    group_query_interval_seconds: normalizeInterval(
      groupQuery?.interval_seconds
    ),
    group_query_source_channel_id: normalizeSourceChannelId(
      groupQuery?.source_channel_id
    ),
    group_query_access_token: groupQuery?.access_token || '',
    group_query_refresh_token: groupQuery?.refresh_token || '',
    group_query_user_id: groupQuery?.user_id || '',
    group_query_request_url: request.url || template.request.url,
    group_query_request_method: request.method || template.request.method,
    group_query_request_headers: stringifyHeaders(
      request.headers,
      template.request.headers
    ),
    group_query_request_body: request.body || '',
    group_query_data_path: extractor.data_path || template.extractor.data_path,
    group_query_desc_path: extractor.desc_path || template.extractor.desc_path,
    group_query_ratio_path:
      extractor.ratio_path || template.extractor.ratio_path,
    group_query_success_path:
      extractor.success_path || template.extractor.success_path,
    group_query_success_value:
      extractor.success_value || template.extractor.success_value,
    group_query_success_optional:
      typeof extractor.success_optional === 'boolean'
        ? extractor.success_optional
        : template.extractor.success_optional,
    group_query_message_path:
      extractor.message_path || template.extractor.message_path,
    group_query_last_check_time: Number(groupQuery?.last_check_time) || 0,
    group_query_last_result: groupQuery?.last_result || null,
    group_query_last_error: groupQuery?.last_error || '',
  }
}

// ============================================================================
// Transform Functions
// ============================================================================

/**
 * Transform Channel from API to Form default values
 */
export function transformChannelToFormDefaults(
  channel: Channel
): ChannelFormValues {
  // Parse channel extra settings from setting field
  let extraSettings = {
    request_body_compression: parseRequestBodyCompression(undefined),
    websocket_permessage_deflate: true,
    responses_image_urls: false,
    force_format: false,
    thinking_to_content: false,
    proxy: '',
    pass_through_body_enabled: false,
    system_prompt: '',
    system_prompt_override: false,
  }

  if (channel.setting) {
    try {
      const parsed = JSON.parse(channel.setting)
      extraSettings = {
        request_body_compression: parseRequestBodyCompression(
          parsed.request_body_compression,
          parsed.request_body_gzip
        ),
        websocket_permessage_deflate:
          parsed.websocket_permessage_deflate !== false,
        responses_image_urls: parsed.responses_image_urls ?? false,
        force_format: parsed.force_format || false,
        thinking_to_content: parsed.thinking_to_content || false,
        proxy: parsed.proxy || '',
        pass_through_body_enabled: parsed.pass_through_body_enabled || false,
        system_prompt: parsed.system_prompt || '',
        system_prompt_override: parsed.system_prompt_override || false,
      }
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error('Failed to parse channel setting:', error)
    }
  }

  // Parse type-specific settings from settings field
  let vertexKeyType: 'json' | 'api_key' = 'json'
  let azureResponsesVersion = ''
  let isEnterpriseAccount = false
  let awsKeyType: 'ak_sk' | 'api_key' = 'ak_sk'
  let serviceTierMode: ChannelServiceTierMode =
    extraSettings.pass_through_body_enabled ||
    (channel.type === 57 && !!channel.openai_account_id)
      ? 'passthrough'
      : 'disabled'
  let serviceTierSchedule: ChannelFormValues['service_tier_schedule'] = null
  let disableStore = false
  let allowSafetyIdentifier = false
  let allowIncludeObfuscation = false
  let responsesImageGenerationToolFilterEnabled = true
  let responsesWebSearchToolEnabled = true
  let supportsResponsesWebSocket = true
  let useResponsesWebSocket = false
  let reuseResponsesWebSocket = true
  let hideGroupConcurrency = false
  let autoTestEnabled = true
  let disabledUserIds: number[] = []
  let codexAccess: ChannelClientAccess = 'unrestricted'
  let claudeCodeAccess: ChannelClientAccess = 'unrestricted'
  let allowInferenceGeo = false
  let allowSpeed = false
  let claudeBetaQuery = false
  let upstreamModelUpdateCheckEnabled = false
  let upstreamModelUpdateAutoSyncEnabled = false
  let upstreamModelUpdateIgnoredModels = ''
  let balanceQueryDefaults = getBalanceQueryFormDefaults(undefined)
  let groupQueryDefaults = getGroupQueryFormDefaults(undefined)

  if (channel.settings) {
    const parsed = parseSettingsObject(channel.settings)
    const ids = disabledUserIdsSchema.safeParse(parsed.disabled_user_ids)
    if (ids.success) disabledUserIds = [...new Set(ids.data)]
    vertexKeyType = parsed.vertex_key_type === 'api_key' ? 'api_key' : 'json'
    azureResponsesVersion =
      typeof parsed.azure_responses_version === 'string'
        ? parsed.azure_responses_version
        : ''
    isEnterpriseAccount = parsed.openrouter_enterprise === true
    awsKeyType = parsed.aws_key_type === 'api_key' ? 'api_key' : 'ak_sk'
    const tierMode = serviceTierModeSchema.safeParse(parsed.service_tier_mode)
    if (tierMode.success) {
      serviceTierMode = tierMode.data
    } else if (
      !extraSettings.pass_through_body_enabled &&
      typeof parsed.allow_service_tier === 'boolean'
    ) {
      serviceTierMode = parsed.allow_service_tier ? 'passthrough' : 'disabled'
    }
    const schedule = storedTierSchedule.safeParse(parsed.service_tier_schedule)
    if (schedule.success) {
      if (schedule.data.at * 1000 <= Date.now()) {
        serviceTierMode = schedule.data.mode
      } else {
        serviceTierSchedule = {
          at: tierSwitchTime(schedule.data.at),
          mode: schedule.data.mode,
        }
      }
    }
    disableStore = parsed.disable_store === true
    allowSafetyIdentifier = parsed.allow_safety_identifier === true
    allowIncludeObfuscation = parsed.allow_include_obfuscation === true
    responsesImageGenerationToolFilterEnabled =
      parsed.disable_responses_image_generation_tool_filter !== true
    responsesWebSearchToolEnabled =
      parsed.disable_responses_web_search_tool !== true
    supportsResponsesWebSocket = parsed.supports_responses_websocket !== false
    useResponsesWebSocket = parsed.use_responses_websocket === true
    reuseResponsesWebSocket = parsed.reuse_responses_websocket !== false
    hideGroupConcurrency = parsed.hide_group_concurrency === true
    autoTestEnabled = parsed.auto_test_enabled !== false
    if (isJsonObjectValue(parsed.client_restrictions)) {
      codexAccess = parseClientAccess(parsed.client_restrictions.codex)
      claudeCodeAccess = parseClientAccess(
        parsed.client_restrictions.claude_code
      )
    } else if (parsed.disable_claude_code === true) {
      claudeCodeAccess = 'deny'
    }
    allowInferenceGeo = parsed.allow_inference_geo === true
    allowSpeed = parsed.allow_speed === true
    claudeBetaQuery = parsed.claude_beta_query === true
    upstreamModelUpdateCheckEnabled =
      parsed.upstream_model_update_check_enabled === true
    upstreamModelUpdateAutoSyncEnabled =
      parsed.upstream_model_update_auto_sync_enabled === true
    upstreamModelUpdateIgnoredModels = Array.isArray(
      parsed.upstream_model_update_ignored_models
    )
      ? parsed.upstream_model_update_ignored_models.join(',')
      : ''
    balanceQueryDefaults = getBalanceQueryFormDefaults(
      isJsonObjectValue(parsed.balance_query)
        ? (parsed.balance_query as BalanceQueryConfig)
        : undefined
    )
    groupQueryDefaults = getGroupQueryFormDefaults(
      isJsonObjectValue(parsed.group_query)
        ? (parsed.group_query as GroupQueryConfig)
        : undefined
    )
  }

  return {
    name: channel.name || '',
    provider_id: channel.provider_id || 0,
    type: channel.type,
    base_url: channel.base_url || '',
    key: '', // Never populate key from backend for security
    openai_organization: channel.openai_organization || '',
    models: channel.models || '',
    model_mapping: channel.model_mapping || '',
    priority: channel.priority || 0,
    weight: channel.weight || 0,
    concurrency_limit: concurrencyFormValue(channel.concurrency_limit),
    hide_group_concurrency: hideGroupConcurrency,
    test_model: channel.test_model || '',
    auto_ban: channel.auto_ban ?? 1,
    auto_test_enabled: autoTestEnabled,
    disabled_user_ids: disabledUserIds,
    codex_access: codexAccess,
    claude_code_access: claudeCodeAccess,
    status: channel.status,
    status_code_mapping: channel.status_code_mapping || '',
    tag: channel.tag || '',
    remark: channel.remark || '',
    setting: channel.setting || '',
    param_override: channel.param_override || '',
    header_override: channel.header_override || '',
    settings: channel.settings || '{}',
    other: channel.other || '',
    multi_key_mode: 'single',
    multi_key_type: channel.channel_info.multi_key_mode || 'random',
    batch_add_set_key_prefix_2_name: false,
    key_mode: 'append', // Default to append mode for editing multi-key channels
    // Channel extra settings
    ...extraSettings,
    // Type-specific settings
    is_enterprise_account: isEnterpriseAccount,
    vertex_key_type: vertexKeyType,
    azure_responses_version: azureResponsesVersion,
    supports_responses_websocket: supportsResponsesWebSocket,
    use_responses_websocket: useResponsesWebSocket,
    reuse_responses_websocket: reuseResponsesWebSocket,
    aws_key_type: awsKeyType,
    service_tier_mode: serviceTierMode,
    service_tier_schedule: serviceTierSchedule,
    disable_store: disableStore,
    allow_include_obfuscation: allowIncludeObfuscation,
    allow_inference_geo: allowInferenceGeo,
    allow_speed: allowSpeed,
    claude_beta_query: claudeBetaQuery,
    allow_safety_identifier: allowSafetyIdentifier,
    responses_image_generation_tool_filter_enabled:
      responsesImageGenerationToolFilterEnabled,
    responses_web_search_tool_enabled: responsesWebSearchToolEnabled,
    upstream_model_update_check_enabled: upstreamModelUpdateCheckEnabled,
    upstream_model_update_auto_sync_enabled: upstreamModelUpdateAutoSyncEnabled,
    upstream_model_update_ignored_models: upstreamModelUpdateIgnoredModels,
    ...balanceQueryDefaults,
    ...groupQueryDefaults,
  }
}

export function transformProviderToCreateDefaults(
  provider: ProviderRow
): ChannelFormValues {
  const sourceChannel = provider.children?.[0]

  return {
    ...CHANNEL_FORM_DEFAULT_VALUES,
    provider_id: provider.provider_id,
    type: sourceChannel?.type || CHANNEL_FORM_DEFAULT_VALUES.type,
    base_url: provider.base_url || sourceChannel?.base_url || '',
    models: sourceChannel?.models || CHANNEL_FORM_DEFAULT_VALUES.models,
  }
}

/**
 * Build the setting JSON string from form extra settings
 */
function buildSettingJSON(formData: ChannelFormValues): string {
  const settingObj = {
    request_body_compression: formData.request_body_compression ?? 'zstd',
    websocket_permessage_deflate: formData.websocket_permessage_deflate ?? true,
    responses_image_urls: formData.responses_image_urls ?? false,
    force_format: formData.force_format || false,
    thinking_to_content: formData.thinking_to_content || false,
    proxy: formData.proxy || '',
    pass_through_body_enabled: formData.pass_through_body_enabled || false,
    system_prompt: formData.system_prompt || '',
    system_prompt_override: formData.system_prompt_override || false,
  }
  return JSON.stringify(settingObj)
}

/**
 * Build the settings JSON string (for type-specific config like vertex_key_type)
 */
function buildSettingsJSON(formData: ChannelFormValues): string {
  let settingsObj: Record<string, unknown> = {}

  // Try to parse existing settings first
  if (formData.settings && formData.settings !== '{}') {
    settingsObj = parseSettingsObject(formData.settings)
  }

  // Add vertex_key_type for Vertex AI channels (type 41)
  if (formData.type === 41) {
    settingsObj.vertex_key_type = formData.vertex_key_type || 'json'
  } else if ('vertex_key_type' in settingsObj) {
    delete settingsObj.vertex_key_type
  }

  // Add azure_responses_version for Azure channels (type 3)
  if (formData.type === 3 && formData.azure_responses_version) {
    settingsObj.azure_responses_version = formData.azure_responses_version
  } else if ('azure_responses_version' in settingsObj) {
    delete settingsObj.azure_responses_version
  }

  // Add enterprise account setting for OpenRouter (type 20)
  if (formData.type === 20) {
    settingsObj.openrouter_enterprise = formData.is_enterprise_account === true
  } else if ('openrouter_enterprise' in settingsObj) {
    delete settingsObj.openrouter_enterprise
  }

  // Add aws_key_type for AWS channels (type 33)
  if (formData.type === 33) {
    settingsObj.aws_key_type = formData.aws_key_type || 'ak_sk'
  } else if ('aws_key_type' in settingsObj) {
    delete settingsObj.aws_key_type
  }

  // Field passthrough controls:
  // - OpenAI, Anthropic and Codex: service_tier_mode and legacy switch
  // - OpenAI only: disable_store, allow_safety_identifier
  delete settingsObj.service_tier_schedule
  if (formData.type === 1 || formData.type === 14 || formData.type === 57) {
    settingsObj.service_tier_mode = formData.service_tier_mode ?? 'disabled'
    settingsObj.allow_service_tier =
      formData.service_tier_mode === 'passthrough'
    const schedule = formData.service_tier_schedule
    if (schedule) {
      settingsObj.service_tier_schedule = {
        at: tierSwitchTimestamp(schedule.at),
        mode: schedule.mode,
      }
    }
  } else {
    delete settingsObj.service_tier_mode
    delete settingsObj.allow_service_tier
  }

  if (formData.type === 1) {
    settingsObj.disable_store = formData.disable_store === true
    settingsObj.allow_safety_identifier =
      formData.allow_safety_identifier === true
    settingsObj.allow_include_obfuscation =
      formData.allow_include_obfuscation === true
    settingsObj.allow_inference_geo = formData.allow_inference_geo === true
  } else {
    if ('disable_store' in settingsObj) delete settingsObj.disable_store
    if ('allow_safety_identifier' in settingsObj)
      delete settingsObj.allow_safety_identifier
    if ('allow_include_obfuscation' in settingsObj)
      delete settingsObj.allow_include_obfuscation
    if (formData.type !== 14 && 'allow_inference_geo' in settingsObj)
      delete settingsObj.allow_inference_geo
  }

  if (formData.type === 1 || formData.type === 57) {
    settingsObj.disable_responses_image_generation_tool_filter =
      formData.responses_image_generation_tool_filter_enabled !== true
    settingsObj.disable_responses_web_search_tool =
      formData.responses_web_search_tool_enabled !== true
  } else {
    if ('disable_responses_image_generation_tool_filter' in settingsObj) {
      delete settingsObj.disable_responses_image_generation_tool_filter
    }
    if ('disable_responses_web_search_tool' in settingsObj) {
      delete settingsObj.disable_responses_web_search_tool
    }
  }

  if (formData.type === 1 || formData.type === 3 || formData.type === 57) {
    if (formData.reuse_responses_websocket === false) {
      settingsObj.reuse_responses_websocket = false
    } else {
      delete settingsObj.reuse_responses_websocket
    }
    if (formData.supports_responses_websocket === false) {
      settingsObj.supports_responses_websocket = false
    } else if ('supports_responses_websocket' in settingsObj) {
      delete settingsObj.supports_responses_websocket
    }
    if (formData.use_responses_websocket === true) {
      settingsObj.use_responses_websocket = true
    } else {
      delete settingsObj.use_responses_websocket
    }
  } else {
    delete settingsObj.supports_responses_websocket
    delete settingsObj.use_responses_websocket
    delete settingsObj.reuse_responses_websocket
  }

  if (formData.hide_group_concurrency) {
    settingsObj.hide_group_concurrency = true
  } else {
    delete settingsObj.hide_group_concurrency
  }

  if (formData.auto_test_enabled !== undefined) {
    settingsObj.auto_test_enabled = formData.auto_test_enabled
  }

  if (formData.disabled_user_ids.length > 0) {
    settingsObj.disabled_user_ids = [...new Set(formData.disabled_user_ids)]
  } else {
    delete settingsObj.disabled_user_ids
  }

  const codexAccess = formData.codex_access ?? 'unrestricted'
  const claudeCodeAccess = formData.claude_code_access ?? 'unrestricted'
  if (codexAccess !== 'unrestricted' || claudeCodeAccess !== 'unrestricted') {
    settingsObj.client_restrictions = {
      codex: codexAccess,
      claude_code: claudeCodeAccess,
    }
  } else {
    delete settingsObj.client_restrictions
  }
  delete settingsObj.disable_claude_code

  // Anthropic (type 14): claude_beta_query, allow_inference_geo, allow_speed
  if (formData.type === 14) {
    settingsObj.allow_inference_geo = formData.allow_inference_geo === true
    settingsObj.allow_speed = formData.allow_speed === true
    settingsObj.claude_beta_query = formData.claude_beta_query === true
  } else {
    if ('allow_speed' in settingsObj) delete settingsObj.allow_speed
    if ('claude_beta_query' in settingsObj) delete settingsObj.claude_beta_query
  }

  delete settingsObj.balance_query
  delete settingsObj.group_query

  // Upstream model update settings (for model-fetchable channel types)
  if (MODEL_FETCHABLE_TYPES.has(formData.type)) {
    settingsObj.upstream_model_update_check_enabled =
      formData.upstream_model_update_check_enabled === true
    settingsObj.upstream_model_update_auto_sync_enabled =
      settingsObj.upstream_model_update_check_enabled === true &&
      formData.upstream_model_update_auto_sync_enabled === true
    settingsObj.upstream_model_update_ignored_models = Array.from(
      new Set(
        String(formData.upstream_model_update_ignored_models || '')
          .split(',')
          .map((model) => model.trim())
          .filter(Boolean)
      )
    )
    if (
      !Array.isArray(settingsObj.upstream_model_update_last_detected_models) ||
      settingsObj.upstream_model_update_check_enabled !== true
    ) {
      settingsObj.upstream_model_update_last_detected_models = []
    }
    if (typeof settingsObj.upstream_model_update_last_check_time !== 'number') {
      settingsObj.upstream_model_update_last_check_time = 0
    }
  }

  return JSON.stringify(settingsObj)
}

function normalizeBaseUrl(value: string | undefined): string {
  return String(value || '')
    .trim()
    .replace(/\/+$/, '')
}

/**
 * Transform form data to API payload for creating channel
 */
export function transformFormDataToCreatePayload(
  formData: ChannelFormValues
): AddChannelRequest {
  const mode = formData.multi_key_mode || 'single'

  const channel: AddChannelRequest['channel'] = {
    provider_id: formData.provider_id || 0,
    name: formData.name,
    type: formData.type,
    base_url: normalizeBaseUrl(formData.base_url) || null,
    key: formData.key,
    openai_organization: formData.openai_organization || null,
    models: formData.models,
    model_mapping: formData.model_mapping || null,
    priority: formData.priority || null,
    weight: formData.weight || null,
    concurrency_limit: formData.concurrency_limit ?? -1,
    test_model: formData.test_model || null,
    auto_ban: formData.auto_ban ?? 1,
    status: formData.status,
    status_code_mapping: formData.status_code_mapping || null,
    tag: formData.tag || null,
    remark: formData.remark || '',
    setting: buildSettingJSON(formData),
    param_override: formData.param_override || null,
    header_override: formData.header_override || null,
    settings: buildSettingsJSON(formData),
    other: formData.other || '',
  }

  // Clean up empty strings to null for optional fields
  Object.keys(channel).forEach((key) => {
    if (channel[key as keyof typeof channel] === '') {
      ;(channel as Record<string, unknown>)[key] = null
    }
  })

  return {
    mode,
    multi_key_mode:
      mode === 'multi_to_single' ? formData.multi_key_type : undefined,
    batch_add_set_key_prefix_2_name:
      mode === 'batch' ? formData.batch_add_set_key_prefix_2_name : undefined,
    channel,
  }
}

/**
 * Transform form data to API payload for updating channel
 */
export function transformFormDataToUpdatePayload(
  formData: ChannelFormValues,
  channelId: number
): Partial<Channel> {
  const payload: Partial<Channel> = {
    id: channelId,
    provider_id: formData.provider_id || 0,
    name: formData.name,
    type: formData.type,
    base_url: normalizeBaseUrl(formData.base_url) || null,
    openai_organization: formData.openai_organization || null,
    models: formData.models,
    model_mapping: formData.model_mapping || null,
    priority: formData.priority ?? 0,
    weight: formData.weight ?? 0,
    concurrency_limit: formData.concurrency_limit ?? -1,
    test_model: formData.test_model || null,
    auto_ban: formData.auto_ban ?? 1,
    status: formData.status,
    status_code_mapping: formData.status_code_mapping || null,
    tag: formData.tag || null,
    remark: formData.remark || '',
    setting: buildSettingJSON(formData),
    param_override: formData.param_override || null,
    header_override: formData.header_override || null,
    settings: buildSettingsJSON(formData),
    other: formData.other || '',
  }

  // Only include key if it was changed (not empty)
  if (formData.key && formData.key.trim()) {
    payload.key = formData.key
  }

  // Clean up empty strings to null for optional fields
  Object.keys(payload).forEach((key) => {
    if (payload[key as keyof typeof payload] === '') {
      ;(payload as Record<string, unknown>)[key] = null
    }
  })

  // Send explicit empty strings for nullable fields so GORM updates can clear them.
  payload.base_url = normalizeBaseUrl(formData.base_url) || ''
  payload.openai_organization = formData.openai_organization || ''
  payload.test_model = formData.test_model || ''
  payload.tag = formData.tag || ''
  payload.remark = formData.remark || ''
  payload.model_mapping = formData.model_mapping || ''
  payload.status_code_mapping = formData.status_code_mapping || ''
  payload.param_override = formData.param_override || ''
  payload.header_override = formData.header_override || ''

  return payload
}

// ============================================================================
// Validation Helpers
// ============================================================================

/**
 * Validate JSON string
 */
export function validateJSON(value: string): boolean {
  if (!value || value.trim() === '') return true
  try {
    JSON.parse(value)
    return true
  } catch {
    return false
  }
}

/**
 * Validate model mapping format
 */
export function validateModelMapping(value: string): boolean {
  if (!value || value.trim() === '') return true
  return validateJSON(value)
}

/**
 * Parse models string to array
 */
export function parseModels(models: string): string[] {
  if (!models) return []
  return models
    .split(',')
    .map((m) => m.trim())
    .filter((m) => m.length > 0)
}

/**
 * Parse groups string to array
 */
export function parseGroups(groups: string): string[] {
  if (!groups) return []
  return groups
    .split(',')
    .map((g) => g.trim())
    .filter((g) => g.length > 0)
}

/**
 * Format models array to string
 */
export function formatModels(models: string[]): string {
  return models.join(',')
}

/**
 * Format groups array to string
 */
export function formatGroups(groups: string[]): string {
  return groups.join(',')
}
