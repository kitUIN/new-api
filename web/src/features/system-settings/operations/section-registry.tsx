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
import { SystemBehaviorSection } from '../general/system-behavior-section'
import { EmailSettingsSection } from '../integrations/email-settings-section'
import { MonitoringSettingsSection } from '../integrations/monitoring-settings-section'
import { WorkerSettingsSection } from '../integrations/worker-settings-section'
import { CodexHelperSection } from '../maintenance/codex-helper-section'
import { LogSettingsSection } from '../maintenance/log-settings-section'
import { PerformanceSection } from '../maintenance/performance-section'
import { RelayAssetSection } from '../maintenance/relay-asset-section'
import { RequestClientSettingsSection } from '../maintenance/request-client-settings-section'
import { ServiceProbeSection } from '../maintenance/service-probe-section'
import { UpdateCheckerSection } from '../maintenance/update-checker-section'
import type { OperationsSettings } from '../types'
import { operationsSections } from './section-meta'

export const getOperationsSectionContent = operationsSections.render<
  [OperationsSettings, string | null | undefined, number | null | undefined]
>({
  'request-clients': (settings: OperationsSettings) => (
    <RequestClientSettingsSection
      key={settings.RequestClientRules}
      value={settings.RequestClientRules}
    />
  ),
  'codex-helper': (settings: OperationsSettings) => (
    <CodexHelperSection
      key={settings.CodexHelper}
      value={settings.CodexHelper}
    />
  ),
  'service-probes': () => <ServiceProbeSection />,
  'relay-assets': (settings: OperationsSettings) => (
    <RelayAssetSection settings={settings} />
  ),
  behavior: (settings: OperationsSettings) => (
    <SystemBehaviorSection
      defaultValues={{
        RetryTimes: settings.RetryTimes,
        DefaultCollapseSidebar: settings.DefaultCollapseSidebar,
        DemoSiteEnabled: settings.DemoSiteEnabled,
        SelfUseModeEnabled: settings.SelfUseModeEnabled,
      }}
    />
  ),
  monitoring: (settings: OperationsSettings) => (
    <MonitoringSettingsSection
      defaultValues={{
        ChannelDisableThreshold: settings.ChannelDisableThreshold,
        QuotaRemindThreshold: settings.QuotaRemindThreshold,
        AutomaticDisableChannelEnabled: settings.AutomaticDisableChannelEnabled,
        AutomaticEnableChannelEnabled: settings.AutomaticEnableChannelEnabled,
        AutomaticDisableKeywords: settings.AutomaticDisableKeywords,
        AutomaticDisableStatusCodes: settings.AutomaticDisableStatusCodes,
        AutomaticRetryStatusCodes: settings.AutomaticRetryStatusCodes,
        'monitor_setting.auto_test_channel_enabled':
          settings['monitor_setting.auto_test_channel_enabled'],
        'monitor_setting.auto_test_channel_minutes':
          settings['monitor_setting.auto_test_channel_minutes'],
        'monitor_setting.auto_test_channel_skip_groups':
          settings['monitor_setting.auto_test_channel_skip_groups'],
      }}
    />
  ),
  email: (settings: OperationsSettings) => (
    <EmailSettingsSection
      defaultValues={{
        SMTPServer: settings.SMTPServer,
        SMTPPort: settings.SMTPPort,
        SMTPAccount: settings.SMTPAccount,
        SMTPFrom: settings.SMTPFrom,
        SMTPToken: settings.SMTPToken,
        SMTPSSLEnabled: settings.SMTPSSLEnabled,
        SMTPForceAuthLogin: settings.SMTPForceAuthLogin,
      }}
    />
  ),
  worker: (settings: OperationsSettings) => (
    <WorkerSettingsSection
      defaultValues={{
        WorkerUrl: settings.WorkerUrl,
        WorkerValidKey: settings.WorkerValidKey,
        WorkerAllowHttpImageRequestEnabled:
          settings.WorkerAllowHttpImageRequestEnabled,
      }}
    />
  ),
  logs: (settings: OperationsSettings) => (
    <LogSettingsSection
      defaultEnabled={Boolean(settings.LogConsumeEnabled)}
      defaultRequestDetailMode={settings.LogRequestDetailMode}
    />
  ),
  performance: (settings: OperationsSettings) => (
    <PerformanceSection
      defaultValues={{
        'performance_setting.disk_cache_enabled':
          settings['performance_setting.disk_cache_enabled'] ?? false,
        'performance_setting.disk_cache_threshold_mb':
          settings['performance_setting.disk_cache_threshold_mb'] ?? 10,
        'performance_setting.disk_cache_max_size_mb':
          settings['performance_setting.disk_cache_max_size_mb'] ?? 1024,
        'performance_setting.disk_cache_path':
          settings['performance_setting.disk_cache_path'] ?? '',
        'performance_setting.monitor_enabled':
          settings['performance_setting.monitor_enabled'] ?? false,
        'performance_setting.monitor_cpu_threshold':
          settings['performance_setting.monitor_cpu_threshold'] ?? 90,
        'performance_setting.monitor_memory_threshold':
          settings['performance_setting.monitor_memory_threshold'] ?? 90,
        'performance_setting.monitor_disk_threshold':
          settings['performance_setting.monitor_disk_threshold'] ?? 95,
        'perf_metrics_setting.enabled':
          settings['perf_metrics_setting.enabled'] ?? true,
        'perf_metrics_setting.flush_interval':
          settings['perf_metrics_setting.flush_interval'] ?? 5,
        'perf_metrics_setting.bucket_time':
          settings['perf_metrics_setting.bucket_time'] ?? 'hour',
        'perf_metrics_setting.retention_days':
          settings['perf_metrics_setting.retention_days'] ?? 0,
      }}
    />
  ),
  'update-checker': (
    settings: OperationsSettings,
    currentVersion?: string | null,
    startTime?: number | null
  ) => (
    <UpdateCheckerSection
      key={settings.GitHubUpdateRepository}
      currentVersion={currentVersion}
      startTime={startTime}
      githubRepository={settings.GitHubUpdateRepository}
    />
  ),
})
