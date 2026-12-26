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
import { useMemo } from 'react'
import { useFormContext, useWatch } from 'react-hook-form'
import { RefreshCw, Settings, SlidersHorizontal } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { sideDrawerSectionClassName } from '@/components/drawer-layout'
import { MODEL_FETCHABLE_TYPES } from '../../../constants'
import type { ChannelFormValues } from '../../../lib'
import { CardHeading, SubHeading } from './channel-section-headings'
import { formatUnixTime } from './format-unix-time'

const UPSTREAM_DETECTED_MODEL_PREVIEW_LIMIT = 8
function parseSettingsRecord(
  settings: string | undefined
): Record<string, unknown> {
  if (!settings?.trim()) return {}
  try {
    const parsed = JSON.parse(settings)
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>
    }
  } catch {
    return {}
  }
  return {}
}

export function ChannelExtraSettings({
  openAIAccountID,
}: {
  openAIAccountID?: number
}) {
  const form = useFormContext<ChannelFormValues>()
  const { t } = useTranslation()
  const currentType = useWatch({ control: form.control, name: 'type' })
  const supportsResponsesWS =
    currentType === 1 || currentType === 3 || currentType === 57
  const useResponsesWebsocket = useWatch({
    control: form.control,
    name: 'use_responses_websocket',
  })
  const upstreamModelUpdateCheckEnabled = useWatch({
    control: form.control,
    name: 'upstream_model_update_check_enabled',
  })
  const currentSettings = useWatch({ control: form.control, name: 'settings' })
  const upstreamUpdateMeta = useMemo(() => {
    const settings = parseSettingsRecord(currentSettings)
    const detectedModels = Array.isArray(
      settings.upstream_model_update_last_detected_models
    )
      ? settings.upstream_model_update_last_detected_models
          .map((model) => String(model || '').trim())
          .filter(Boolean)
      : []

    return {
      lastCheckTime: settings.upstream_model_update_last_check_time,
      detectedModels: Array.from(new Set(detectedModels)),
    }
  }, [currentSettings])

  const upstreamDetectedModelsPreview = upstreamUpdateMeta.detectedModels.slice(
    0,
    UPSTREAM_DETECTED_MODEL_PREVIEW_LIMIT
  )
  const upstreamDetectedModelsOmittedCount =
    upstreamUpdateMeta.detectedModels.length -
    upstreamDetectedModelsPreview.length

  return (
    <div className={sideDrawerSectionClassName()}>
      <CardHeading
        title={t('Channel Extra Settings')}
        icon={<Settings className='h-4 w-4' />}
      />
      {(currentType === 1 ||
        currentType === 3 ||
        currentType === 14 ||
        currentType === 57) && (
        <div className='border-border/60 flex flex-col gap-3 border-y py-4'>
          <SubHeading
            title={t('Field passthrough controls')}
            icon={<SlidersHorizontal className='h-3.5 w-3.5' />}
          />

          <div className='divide-border space-y-0 divide-y border-y'>
            {(currentType === 1 ||
              currentType === 14 ||
              (currentType === 57 && !!openAIAccountID)) && (
              <FormField
                control={form.control}
                name='allow_service_tier'
                render={({ field }) => (
                  <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                    <div className='space-y-0.5'>
                      <FormLabel className='text-sm'>
                        {t('Allow service_tier passthrough')}
                      </FormLabel>
                      <FormDescription>
                        {t('Pass through the service_tier field')}
                      </FormDescription>
                    </div>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />
            )}

            {supportsResponsesWS && (
              <FormField
                control={form.control}
                name='supports_responses_websocket'
                render={({ field }) => (
                  <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                    <div className='space-y-0.5'>
                      <FormLabel className='text-sm'>
                        {t('客户端 WS 优先使用上游 WebSocket')}
                      </FormLabel>
                      <FormDescription>
                        {t(
                          '客户端始终可以连接 WebSocket。上游不支持时自动改用 SSE。关闭此项可跳过上游握手，直接使用 SSE。'
                        )}
                      </FormDescription>
                    </div>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />
            )}

            {supportsResponsesWS && (
              <FormField
                control={form.control}
                name='use_responses_websocket'
                render={({ field }) => (
                  <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                    <div className='space-y-0.5'>
                      <FormLabel className='text-sm'>
                        {t('Use WebSocket for upstream requests')}
                      </FormLabel>
                      <FormDescription>
                        {t(
                          'Send Responses requests over WebSocket and automatically convert Chat Completions; clients keep HTTP/SSE. Overrides body passthrough for Chat Completions.'
                        )}
                      </FormDescription>
                    </div>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />
            )}

            {supportsResponsesWS && useResponsesWebsocket && (
              <FormField
                control={form.control}
                name='reuse_responses_websocket'
                render={({ field }) => (
                  <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                    <div className='space-y-0.5'>
                      <FormLabel className='text-sm'>
                        {t('channels.wsContinuation.label')}
                      </FormLabel>
                      <FormDescription>
                        {t('channels.wsContinuation.description')}
                      </FormDescription>
                    </div>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />
            )}

            {(currentType === 1 || currentType === 57) && (
              <>
                <FormField
                  control={form.control}
                  name='responses_image_generation_tool_filter_enabled'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Filter Responses image generation tool')}
                        </FormLabel>
                        <FormDescription>
                          {t(
                            'Remove image_generation tools before forwarding Responses requests upstream'
                          )}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='responses_web_search_tool_enabled'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Enable Responses web search tool')}
                        </FormLabel>
                        <FormDescription>
                          {t(
                            'Turn off to remove web_search tools before forwarding Responses requests upstream'
                          )}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
              </>
            )}

            {currentType === 1 && (
              <>
                <FormField
                  control={form.control}
                  name='disable_store'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Disable store passthrough')}
                        </FormLabel>
                        <FormDescription>
                          {t('When enabled, the store field will be blocked')}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='allow_safety_identifier'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Allow safety_identifier passthrough')}
                        </FormLabel>
                        <FormDescription>
                          {t('Pass through the safety_identifier field')}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='allow_include_obfuscation'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Allow include usage obfuscation passthrough')}
                        </FormLabel>
                        <FormDescription>
                          {t(
                            'Pass through the include field for usage obfuscation'
                          )}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='allow_inference_geo'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Allow inference geography passthrough')}
                        </FormLabel>
                        <FormDescription>
                          {t(
                            'Pass through the inference_geo field for geographic routing'
                          )}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
              </>
            )}

            {currentType === 14 && (
              <>
                <FormField
                  control={form.control}
                  name='allow_inference_geo'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Allow inference_geo passthrough')}
                        </FormLabel>
                        <FormDescription>
                          {t(
                            'Pass through the inference_geo field for Claude data residency region control'
                          )}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='allow_speed'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Allow speed passthrough')}
                        </FormLabel>
                        <FormDescription>
                          {t(
                            'Pass through the speed field for Claude inference speed mode control'
                          )}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name='claude_beta_query'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                      <div className='space-y-0.5'>
                        <FormLabel className='text-sm'>
                          {t('Allow Claude beta query passthrough')}
                        </FormLabel>
                        <FormDescription>
                          {t(
                            'Pass through the anthropic-beta header for beta features'
                          )}
                        </FormDescription>
                      </div>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
              </>
            )}
          </div>
        </div>
      )}

      <div className='divide-border space-y-0 divide-y border-y'>
        <FormField
          control={form.control}
          name='request_body_compression'
          render={({ field }) => (
            <FormItem className='flex flex-col gap-3 px-4 py-3'>
              <div className='flex flex-col gap-0.5'>
                <FormLabel>
                  {t('channels.requestBodyCompression.label')}
                </FormLabel>
                <FormDescription>
                  {t('channels.requestBodyCompression.description')}
                </FormDescription>
              </div>
              <FormControl>
                <ToggleGroup
                  variant='outline'
                  value={[field.value ?? 'zstd']}
                  onValueChange={(values) => {
                    if (values.length > 0) {
                      field.onChange(values[0])
                    }
                  }}
                  aria-label={t('channels.requestBodyCompression.label')}
                >
                  <ToggleGroupItem value='none'>
                    {t('channels.requestBodyCompression.none')}
                  </ToggleGroupItem>
                  <ToggleGroupItem value='gzip'>
                    {t('channels.requestBodyCompression.gzip')}
                  </ToggleGroupItem>
                  <ToggleGroupItem value='zstd'>
                    {t('channels.requestBodyCompression.zstd')}
                  </ToggleGroupItem>
                </ToggleGroup>
              </FormControl>
            </FormItem>
          )}
        />
        {supportsResponsesWS && (
          <FormField
            control={form.control}
            name='websocket_permessage_deflate'
            render={({ field }) => (
              <FormItem className='flex items-center justify-between gap-3 px-4 py-3'>
                <div className='space-y-0.5'>
                  <FormLabel>{t('channels.wsDeflate.label')}</FormLabel>
                  <FormDescription>
                    {t('channels.wsDeflate.description')}
                  </FormDescription>
                </div>
                <FormControl>
                  <Switch
                    checked={field.value ?? true}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </FormItem>
            )}
          />
        )}
        <FormField
          control={form.control}
          name='responses_image_urls'
          render={({ field }) => (
            <FormItem className='flex items-center justify-between px-4 py-3'>
              <div className='space-y-0.5'>
                <FormLabel>
                  {t('Use temporary URLs for supported images and files')}
                </FormLabel>
                <FormDescription>
                  {t(
                    'Requires an upstream-reachable server address. Disable for random load balancing or Vertex VPC Service Controls.'
                  )}
                  {supportsResponsesWS && (
                    <> {t('channels.wsImageURLs.description')}</>
                  )}
                </FormDescription>
              </div>
              <FormControl>
                <Switch
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              </FormControl>
            </FormItem>
          )}
        />
        {currentType === 1 && (
          <FormField
            control={form.control}
            name='force_format'
            render={({ field }) => (
              <FormItem className='flex items-center justify-between px-4 py-3'>
                <div className='space-y-0.5'>
                  <FormLabel>{t('Force Format')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Force format response to OpenAI standard (OpenAI channel only)'
                    )}
                  </FormDescription>
                </div>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </FormItem>
            )}
          />
        )}

        <FormField
          control={form.control}
          name='thinking_to_content'
          render={({ field }) => (
            <FormItem className='flex items-center justify-between px-4 py-3'>
              <div className='space-y-0.5'>
                <FormLabel>{t('Thinking to Content')}</FormLabel>
                <FormDescription>
                  {t('Convert reasoning_content to <think> tag in content')}
                </FormDescription>
              </div>
              <FormControl>
                <Switch
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              </FormControl>
            </FormItem>
          )}
        />

        <FormField
          control={form.control}
          name='pass_through_body_enabled'
          render={({ field }) => (
            <FormItem className='flex items-center justify-between px-4 py-3'>
              <div className='space-y-0.5'>
                <FormLabel>{t('Pass Through Body')}</FormLabel>
                <FormDescription>
                  {t('Pass request body directly to upstream')}
                </FormDescription>
              </div>
              <FormControl>
                <Switch
                  checked={field.value}
                  onCheckedChange={field.onChange}
                />
              </FormControl>
            </FormItem>
          )}
        />
      </div>

      <FormField
        control={form.control}
        name='proxy'
        render={({ field }) =>
          openAIAccountID ? (
            <></>
          ) : (
            <FormItem>
              <FormLabel>{t('Proxy Address')}</FormLabel>
              <FormControl>
                <Input
                  placeholder={t('socks5://user:pass@host:port')}
                  {...field}
                />
              </FormControl>
              <FormDescription>
                {t('Network proxy for this channel (supports socks5 protocol)')}
              </FormDescription>
              <FormMessage />
            </FormItem>
          )
        }
      />

      <FormField
        control={form.control}
        name='system_prompt'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t('System Prompt')}</FormLabel>
            <FormControl>
              <Textarea
                placeholder={t(
                  'Enter system prompt (user prompt takes priority)'
                )}
                rows={3}
                {...field}
              />
            </FormControl>
            <FormDescription>
              {t('Default system prompt for this channel')}
            </FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={form.control}
        name='system_prompt_override'
        render={({ field }) => (
          <FormItem className='flex items-center justify-between'>
            <div className='space-y-0.5'>
              <FormLabel>{t('System Prompt Concatenation')}</FormLabel>
              <FormDescription>
                {t('Concatenate channel system prompt with user&apos;s prompt')}
              </FormDescription>
            </div>
            <FormControl>
              <Switch checked={field.value} onCheckedChange={field.onChange} />
            </FormControl>
          </FormItem>
        )}
      />

      {MODEL_FETCHABLE_TYPES.has(currentType) && (
        <div className='border-border/60 flex flex-col gap-3 border-y py-4'>
          <SubHeading
            title={t('Upstream Model Detection Settings')}
            icon={<RefreshCw className='h-3.5 w-3.5' />}
          />
          <div className='divide-border space-y-0 divide-y border-y'>
            <FormField
              control={form.control}
              name='upstream_model_update_check_enabled'
              render={({ field }) => (
                <FormItem className='flex items-center justify-between px-4 py-3'>
                  <div className='space-y-0.5'>
                    <FormLabel>{t('Upstream Model Update Check')}</FormLabel>
                    <FormDescription>
                      {t('Periodically check for upstream model changes')}
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='upstream_model_update_auto_sync_enabled'
              render={({ field }) => (
                <FormItem className='flex items-center justify-between px-4 py-3'>
                  <div className='space-y-0.5'>
                    <FormLabel>{t('Auto Sync Upstream Models')}</FormLabel>
                    <FormDescription>
                      {t(
                        'Automatically sync model list when upstream changes are detected'
                      )}
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      disabled={!upstreamModelUpdateCheckEnabled}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          </div>
          <FormField
            control={form.control}
            name='upstream_model_update_ignored_models'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Ignored upstream models')}</FormLabel>
                <FormControl>
                  <Input
                    placeholder={t(
                      'e.g., gpt-4.1-nano,regex:^claude-.*$,regex:^sora-.*$'
                    )}
                    {...field}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Comma-separated exact model names. Prefix with regex: to ignore by regular expression.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <div className='text-muted-foreground space-y-2 border-t pt-3 text-xs'>
            <div>
              <span className='text-foreground font-medium'>
                {t('Last check time')}:
              </span>{' '}
              {formatUnixTime(upstreamUpdateMeta.lastCheckTime)}
            </div>
            <div>
              <span className='text-foreground font-medium'>
                {t('Last detected addable models')}:
              </span>{' '}
              {upstreamUpdateMeta.detectedModels.length === 0 ? (
                t('None')
              ) : (
                <>
                  <span className='break-all'>
                    {upstreamDetectedModelsPreview.join(', ')}
                  </span>
                  {upstreamDetectedModelsOmittedCount > 0 && (
                    <span className='ml-1'>
                      {t('({{total}} total, {{omit}} omitted)', {
                        total: upstreamUpdateMeta.detectedModels.length,
                        omit: upstreamDetectedModelsOmittedCount,
                      })}
                    </span>
                  )}
                </>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
