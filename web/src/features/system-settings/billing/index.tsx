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
import type { FileRoutesById } from '@/routeTree.gen'
import { emptyCCSwitchProfiles } from '@/lib/cc-switch'
import { SettingsPage } from '../components/settings-page'
import type { BillingSettings } from '../types'
import {
  BILLING_DEFAULT_SECTION,
  getBillingSectionMeta,
  type BillingSectionId,
} from './section-meta'
import { getBillingSectionContent } from './section-registry.tsx'

const defaultBillingSettings: BillingSettings = {
  CCSwitchProfiles: emptyCCSwitchProfiles,
  CCSwitchBindings: '{}',
  QuotaForNewUser: 0,
  PreConsumedQuota: 0,
  QuotaForInviter: 0,
  QuotaForInvitee: 0,
  TopUpLink: '',
  'general_setting.docs_link': '',
  'quota_setting.enable_free_model_pre_consume': true,
  'quota_setting.traffic_free_mib': 15,
  'quota_setting.traffic_usd_per_mib': 0,
  USDExchangeRate: 7,
  'general_setting.quota_display_type': 'USD',
  'general_setting.custom_currency_symbol': '¤',
  'general_setting.custom_currency_exchange_rate': 1,
  DisplayInCurrencyEnabled: true,
  DisplayTokenStatEnabled: true,
  ModelPrice: '',
  ModelTokenPrices: '{}',
  ExposeRatioEnabled: false,
  'billing_setting.billing_mode': '{}',
  'billing_setting.billing_expr': '{}',
  'tool_price_setting.prices': '{}',
  TopupGroupRatio: '',
  GroupRatio: '',
  UserUsableGroups: '',
  GroupGroupRatio: '',
  GroupTypes: '{}',
  'group_ratio_setting.group_drawing_resolutions': '{}',
  'group_ratio_setting.group_opening_hours': '{}',
  'group_ratio_setting.subscription_model_ratios': '{}',
  'group_ratio_setting.group_timed_ratios': '{}',
  'group_ratio_setting.group_combinations': '{}',
  AutoGroups: '',
  AutoGroupOrderType: 'priority',
  DefaultUseAutoGroup: false,
  RuleAutoGroupsEnabled: true,
  GroupOverflowAtCapacityEnabled: true,
  SessionRerouteOnTokenGroupChangeEnabled: false,
  'group_ratio_setting.group_special_usable_group': '{}',
  'group_ratio_setting.upstream_group_ratio_bindings': '{}',
  PayAddress: '',
  EpayId: '',
  EpayKey: '',
  Price: 7.3,
  MinTopUp: 1,
  CustomCallbackAddress: '',
  PayMethods: '',
  'payment_setting.amount_options': '',
  'payment_setting.amount_discount': '',
  StripeApiSecret: '',
  StripeWebhookSecret: '',
  StripePriceId: '',
  StripeUnitPrice: 8.0,
  StripeMinTopUp: 1,
  StripePromotionCodesEnabled: false,
  CreemApiKey: '',
  CreemWebhookSecret: '',
  CreemTestMode: false,
  CreemProducts: '[]',
  WaffoEnabled: false,
  WaffoApiKey: '',
  WaffoPrivateKey: '',
  WaffoPublicCert: '',
  WaffoSandboxPublicCert: '',
  WaffoSandboxApiKey: '',
  WaffoSandboxPrivateKey: '',
  WaffoSandbox: false,
  WaffoMerchantId: '',
  WaffoCurrency: 'USD',
  WaffoUnitPrice: 1,
  WaffoMinTopUp: 1,
  WaffoNotifyUrl: '',
  WaffoReturnUrl: '',
  WaffoPayMethods: '[]',
  XznPayEnabled: false,
  XznPayGatewayURL: 'https://pay.xzncraft.cn',
  XznPayCallbackAddress: '',
  XznPayPID: '',
  XznPaySignType: 'MD5',
  XznPayMD5Key: '',
  XznPayPrivateKey: '',
  XznPayPublicKey: '',
  XznPayMinTopUp: 1,
  XznPayMethods: '[]',
  WaffoPancakeMerchantID: '',
  WaffoPancakePrivateKey: '',
  WaffoPancakeReturnURL: '',
  WaffoPancakeStoreID: '',
  WaffoPancakeProductID: '',
  'checkin_setting.enabled': false,
  'checkin_setting.min_quota': 0.002,
  'checkin_setting.max_quota': 0.02,
}

type BillingSettingsPageProps = {
  routePath: keyof FileRoutesById
  defaultSection: BillingSectionId
}

export function BillingSettingsPage(props: BillingSettingsPageProps) {
  return (
    <SettingsPage
      routePath={props.routePath}
      defaultSettings={defaultBillingSettings}
      defaultSection={props.defaultSection}
      getSectionContent={getBillingSectionContent}
      getSectionMeta={getBillingSectionMeta}
    />
  )
}

export function BillingSettings() {
  return (
    <BillingSettingsPage
      routePath='/_authenticated/system-settings/billing/$section'
      defaultSection={BILLING_DEFAULT_SECTION}
    />
  )
}
