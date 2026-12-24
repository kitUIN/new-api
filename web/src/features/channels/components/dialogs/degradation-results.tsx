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
import type { Channel, DegradationResult } from '../../types'

function Result(props: { title: string; result: DegradationResult }) {
  const { t } = useTranslation()
  const result = props.result
  const statuses = {
    passed: t('channels.degradation.hit'),
    mismatch: t('channels.degradation.miss'),
    request_error: t('channels.degradation.requestError'),
  }

  function summary() {
    switch (result.decision) {
      case 'passed':
        return t('channels.degradation.passed')
      case 'mismatch':
        return t('channels.degradation.mismatch')
      case 'invalid_model':
        return t('channels.fingerprint.invalidModel')
      case 'request_error':
        return t('channels.fingerprint.requestError')
      default:
        return t('channels.degradation.detectorError')
    }
  }

  return (
    <div className='grid min-w-0 gap-1 text-sm wrap-anywhere'>
      <div className='text-muted-foreground flex flex-wrap justify-between gap-x-2 text-xs'>
        <span>
          {props.title} · {result.model}
        </span>
        <span>
          {dayjs.unix(result.tested_at).format('YYYY-MM-DD HH:mm:ss')}
        </span>
      </div>
      <div className='font-medium'>{summary()}</div>
      {result.checks?.map((check) => (
        <div key={check.prompt} className='flex justify-between gap-2 text-xs'>
          <span>
            {check.prompt} → {check.expected}
          </span>
          <span
            className={
              check.status === 'passed'
                ? 'text-emerald-700 dark:text-emerald-400'
                : 'text-destructive'
            }
          >
            {statuses[check.status]}
          </span>
        </div>
      ))}
    </div>
  )
}

export function DegradationResults(props: { state: Channel['degradation'] }) {
  const { t } = useTranslation()
  const state = props.state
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
