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
import { formatTimestampToDate } from '@/lib/format'
import type { StatusBadgeProps } from '@/components/status-badge'
import type { TopupStatus } from '../types'

// ============================================================================
// Billing Utility Functions
// ============================================================================

interface StatusConfig {
  variant: StatusBadgeProps['variant']
  label: string
}

/**
 * Status badge configuration
 */
export const STATUS_CONFIG: Record<TopupStatus, StatusConfig> = {
  refund_pending: { variant: 'warning', label: 'walletRefund.pending' },
  refund_processing: { variant: 'warning', label: 'walletRefund.processing' },
  refund_unknown: { variant: 'warning', label: 'walletRefund.unknown' },
  refund_failed: { variant: 'danger', label: 'walletRefund.failed' },
  refund_rejected: { variant: 'neutral', label: 'walletRefund.rejected' },
  refund_success: { variant: 'success', label: 'walletRefund.success' },
  success: {
    variant: 'success',
    label: 'Success',
  },
  pending: {
    variant: 'warning',
    label: 'Pending',
  },
  expired: {
    variant: 'danger',
    label: 'Expired',
  },
  failed: {
    variant: 'danger',
    label: 'Failed',
  },
  frozen: {
    variant: 'warning',
    label: 'Frozen',
  },
  partially_refunded: {
    variant: 'warning',
    label: 'Partially Refunded',
  },
  refunded: {
    variant: 'danger',
    label: 'Refunded',
  },
}

/**
 * Get status badge configuration
 */
export function getStatusConfig(status: TopupStatus): StatusConfig {
  return STATUS_CONFIG[status] || STATUS_CONFIG.pending
}

/**
 * Payment method display names
 */
export const PAYMENT_METHOD_NAMES: Record<string, string> = {
  stripe: 'Stripe',
  alipay: 'Alipay',
  wxpay: 'WeChat Pay',
  qqpay: 'QQ Wallet',
  bank: 'Online Banking',
  jdpay: 'JD Pay',
  unionpay: 'UnionPay',
  usdt: 'USDT',
  paypal: 'PayPal',
  douyinpay: 'Douyin Pay',
  waffo: 'Waffo',
  xzn_pay: 'XznPay',
}

/**
 * Get payment method display name
 */
export function getPaymentMethodName(
  method: string,
  t?: (key: string) => string
): string {
  const name = PAYMENT_METHOD_NAMES[method] || method
  return t ? t(name) : name
}

/**
 * Format timestamp to readable date string
 */
export function formatTimestamp(timestamp: number): string {
  return formatTimestampToDate(timestamp)
}
