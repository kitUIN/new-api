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
import type { TFunction } from 'i18next'
import type {
  Channel,
  ChannelDetector,
  DegradationResult,
  FingerprintResult,
} from '../types'

export type DetectorSource = 'all' | 'manual' | 'scheduled'
type DetectorResult = DegradationResult | FingerprintResult
export type DetectorRecord = {
  id: number
  scheduled: boolean
  result: DetectorResult
}

export function detectorRecords(
  state: Channel[ChannelDetector],
  source: DetectorSource
): DetectorRecord[] {
  const rows: DetectorRecord[] = [...(state?.history ?? [])]
  // Older installations have only a latest snapshot until each source runs again.
  if (state?.manual && !rows.some((row) => !row.scheduled)) {
    rows.push({ id: -1, scheduled: false, result: state.manual })
  }
  if (state?.scheduled && !rows.some((row) => row.scheduled)) {
    rows.push({ id: -2, scheduled: true, result: state.scheduled })
  }
  return rows
    .filter(
      (row) => source === 'all' || row.scheduled === (source === 'scheduled')
    )
    .sort((a, b) => a.result.tested_at - b.result.tested_at || a.id - b.id)
}

export function fingerprintMismatch(result: FingerprintResult): boolean {
  const prediction = result.prediction?.trim()
  return (
    (result.decision === 'scored' || result.decision === 'partial') &&
    !!prediction &&
    prediction.toLowerCase() !== result.model.trim().toLowerCase()
  )
}

type Decision = {
  summary: string
  badge: string
  variant: 'success' | 'warning' | 'danger'
}

export function detectorDecision(
  result: DetectorResult,
  t: TFunction
): Decision {
  const fingerprint = 'used_outputs' in result
  const failure = (summary: string): Decision => ({
    summary,
    badge: fingerprint
      ? t('channels.fingerprint.status.error')
      : t('channels.degradation.status.error'),
    variant: 'warning',
  })
  switch (result.decision) {
    case 'passed':
      return {
        summary: t('channels.degradation.passed'),
        badge: t('channels.degradation.status.passed'),
        variant: 'success',
      }
    case 'mismatch':
      return {
        summary: t('channels.degradation.mismatch'),
        badge: t('channels.degradation.status.mismatch'),
        variant: 'danger',
      }
    case 'scored':
    case 'partial': {
      if (!fingerprint || !result.prediction?.trim())
        return failure(t('channels.fingerprint.unscorable'))
      const summary = t('channels.fingerprint.closest', {
        model: result.prediction,
      })
      if (fingerprintMismatch(result)) {
        return {
          summary,
          badge: t('channels.fingerprint.status.mismatch'),
          variant: 'danger',
        }
      }
      if (result.decision === 'partial') {
        return {
          summary,
          badge: t('channels.fingerprint.status.partial'),
          variant: 'warning',
        }
      }
      return {
        summary,
        badge: t('channels.fingerprint.status.scored'),
        variant: 'success',
      }
    }
    case 'not_model':
      return {
        summary: t('channels.fingerprint.notModel'),
        badge: t('channels.fingerprint.status.notModel'),
        variant: 'danger',
      }
    case 'unscorable':
      return failure(t('channels.fingerprint.unscorable'))
    case 'invalid_model':
      return failure(t('channels.fingerprint.invalidModel'))
    case 'reference_error':
      return failure(t('channels.fingerprint.referenceError'))
    case 'request_error':
      return failure(t('channels.fingerprint.requestError'))
    default:
      return failure(
        fingerprint
          ? t('channels.fingerprint.detectorError')
          : t('channels.degradation.detectorError')
      )
  }
}
