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
import dayjs from 'dayjs'
import { useTranslation } from 'react-i18next'
import type { Channel, FingerprintResult } from '../../types'

function Result({
  title,
  result,
}: {
  title: string
  result: FingerprintResult
}) {
  const { t, i18n } = useTranslation()
  function summary() {
    switch (result.decision) {
      case 'scored':
      case 'partial':
        return t('channels.fingerprint.closest', { model: result.prediction })
      case 'not_model':
        return t('channels.fingerprint.notModel')
      case 'unscorable':
        return t('channels.fingerprint.unscorable')
      case 'invalid_model':
        return t('channels.fingerprint.invalidModel')
      case 'reference_error':
        return t('channels.fingerprint.referenceError')
      case 'request_error':
        return t('channels.fingerprint.requestError')
      default:
        return t('channels.fingerprint.detectorError')
    }
  }
  return (
    <div className='grid min-w-0 gap-1 text-sm wrap-anywhere'>
      <div className='text-muted-foreground flex flex-wrap justify-between gap-x-2 text-xs'>
        <span>
          {title} · {result.model}
        </span>
        <span>
          {dayjs.unix(result.tested_at).format('YYYY-MM-DD HH:mm:ss')}
        </span>
      </div>
      <div className='font-medium'>{summary()}</div>
      {result.prediction && (
        <div className='text-muted-foreground text-xs'>
          {t('channels.fingerprint.samples', { used: result.used_outputs })}
          {result.probability != null && (
            <>
              {' '}
              ·{' '}
              {t('channels.fingerprint.probability', {
                value: result.probability.toLocaleString(i18n.language, {
                  style: 'percent',
                  maximumFractionDigits: 1,
                }),
              })}
            </>
          )}
        </div>
      )}
    </div>
  )
}

export function FingerprintResults({
  state,
}: {
  state: Channel['fingerprint']
}) {
  const { t } = useTranslation()
  if (!state?.manual && !state?.scheduled) return null
  return (
    <div aria-live='polite' className='grid min-w-0 gap-3'>
      {state.manual && (
        <Result
          title={t('channels.fingerprint.manual')}
          result={state.manual}
        />
      )}
      {state.scheduled && (
        <Result
          title={t('channels.fingerprint.automatic')}
          result={state.scheduled}
        />
      )}
    </div>
  )
}
