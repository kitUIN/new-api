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
import { ArrowUpDown } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatBodySize, getRawRequestBodySize } from '../../lib/request-body'
import type { LogOtherData, RequestBodyInfo } from '../../types'
import { DetailSection } from './detail-section'

function EncodingBadge(props: { info?: RequestBodyInfo | null }) {
  const { t } = useTranslation()
  const encoding = props.info?.ws_deflate
    ? 'permessage-deflate'
    : props.info?.encoding
  if (!encoding) return <span className='text-muted-foreground'>-</span>
  if (encoding === 'identity') {
    return (
      <Badge
        variant='outline'
        className='border-border/80 bg-muted/30 text-muted-foreground rounded-md font-mono font-normal'
      >
        {t('未压缩')} (identity)
      </Badge>
    )
  }
  return (
    <Badge variant='secondary' className='rounded-md font-mono font-medium'>
      {encoding}
    </Badge>
  )
}

export function RequestBodySection(props: { other: LogOtherData | null }) {
  const { t } = useTranslation()
  if (
    !props.other ||
    (!props.other.client_request_body && !props.other.upstream_request_body)
  ) {
    return (
      <DetailSection
        icon={<ArrowUpDown className='size-3.5' />}
        label={t('请求体传输')}
      >
        <span className='text-muted-foreground text-xs'>-</span>
      </DetailSection>
    )
  }
  const upstream = props.other.upstream_request_body
  const reasons: Record<string, string> = {
    cold: t('usageLogs.wsCold'),
    scope: t('usageLogs.wsScope'),
    headers: t('usageLogs.wsHeaders'),
    options: t('usageLogs.wsOptions'),
    history: t('usageLogs.wsHistory'),
    previous_id: t('usageLogs.wsPrevious'),
    missing_reasoning: t('usageLogs.wsReasoning'),
    disabled: t('usageLogs.wsDisabled'),
    unsupported: t('usageLogs.wsUnsupported'),
    stale: t('usageLogs.wsStale'),
    rejected: t('usageLogs.wsRejected'),
  }
  const reason = upstream?.ws_miss_reason
  const saved = formatBodySize(upstream?.ws_input_saved_bytes)
  const rows = [
    { label: t('客户端传入'), info: props.other.client_request_body },
    { label: t('发送给上游'), info: props.other.upstream_request_body },
  ]
  const rawSize =
    formatBodySize(
      getRawRequestBodySize(props.other.client_request_body),
      true
    ) ?? '-'
  const imageCount = props.other.client_request_body?.image_count ?? '-'

  return (
    <DetailSection
      icon={<ArrowUpDown className='size-3.5' />}
      label={t('请求体传输')}
      bodyClassName='flex flex-col gap-2.5'
    >
      <div className='flex flex-wrap items-center gap-2 text-xs'>
        <span className='border-border/70 bg-muted/35 dark:bg-muted/20 inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1'>
          <span className='text-muted-foreground'>{t('原始大小')}</span>
          <span className='text-foreground font-mono font-medium tabular-nums'>
            {rawSize}
          </span>
        </span>
        <span className='border-border/70 bg-muted/35 dark:bg-muted/20 inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1'>
          <span className='text-muted-foreground'>{t('图片数量')}</span>
          <span className='text-foreground font-mono font-medium tabular-nums'>
            {imageCount}
          </span>
        </span>
        {(props.other.client_request_body?.audio_count ?? 0) > 0 && (
          <span className='border-border/70 bg-muted/35 dark:bg-muted/20 inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1'>
            <span className='text-muted-foreground'>
              {t('usageLogs.audioCount')}
            </span>
            <span className='text-foreground font-mono font-medium tabular-nums'>
              {props.other.client_request_body?.audio_count}
            </span>
          </span>
        )}
        {upstream?.ws_reused && (
          <Badge variant='secondary'>
            {upstream.ws_delta
              ? t('usageLogs.wsDelta')
              : t('usageLogs.wsReused')}
          </Badge>
        )}
        {upstream?.ws_dial_ms != null && (
          <Badge variant='outline'>
            {t('usageLogs.wsDial', { ms: upstream.ws_dial_ms })}
          </Badge>
        )}
        {upstream?.ws_preflight_ms != null && (
          <Badge variant='outline'>
            {t('usageLogs.wsCheck', { ms: upstream.ws_preflight_ms })}
          </Badge>
        )}
        {saved && (
          <Badge variant='outline'>
            {t('usageLogs.wsSaved', { size: saved })}
          </Badge>
        )}
        {!!upstream?.ws_image_urls && (
          <Badge variant='outline'>
            {t('usageLogs.wsImageURLs', { total: upstream.ws_image_urls })}
          </Badge>
        )}
        {reason && Object.hasOwn(reasons, reason) && (
          <span className='text-muted-foreground'>{reasons[reason]}</span>
        )}
      </div>
      <div className='border-border/70 overflow-hidden rounded-lg border'>
        <Table className='text-xs [&_td]:py-2 [&_td]:text-xs [&_td_*]:text-xs [&_th]:h-8 [&_th]:text-[11px] [&_th_*]:text-[11px]'>
          <TableHeader>
            <TableRow className='bg-muted/40 hover:bg-muted/40 dark:bg-muted/25 dark:hover:bg-muted/25'>
              <TableHead className='text-muted-foreground font-medium'>
                {t('传输方向')}
              </TableHead>
              <TableHead className='text-muted-foreground font-medium'>
                {t('请求体大小')}
              </TableHead>
              <TableHead className='text-muted-foreground font-medium'>
                {t('编码模式')}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((row) => (
              <TableRow key={row.label}>
                <TableCell className='text-foreground font-medium'>
                  {row.label}
                </TableCell>
                <TableCell className='text-foreground font-mono tabular-nums'>
                  {formatBodySize(row.info?.size, true) ?? '-'}
                </TableCell>
                <TableCell>
                  <EncodingBadge info={row.info} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <p className='text-muted-foreground text-[11px] leading-relaxed'>
        {upstream?.ws_deflate
          ? t('usageLogs.wsDeflateNote')
          : t('记录编码后的请求体大小，不含请求头和传输协议开销。')}
      </p>
    </DetailSection>
  )
}
