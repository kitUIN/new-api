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
import { SystemInfoSection } from '../general/system-info-section'
import {
  parseHeaderNavModules,
  parseSidebarModulesAdmin,
  serializeHeaderNavModules,
  serializeSidebarModulesAdmin,
} from '../maintenance/config'
import { HeaderNavigationSection } from '../maintenance/header-navigation-section'
import { NoticeSection } from '../maintenance/notice-section'
import { SidebarModulesSection } from '../maintenance/sidebar-modules-section'
import type { SiteSettings } from '../types'
import { siteSections } from './section-meta'

export const getSiteSectionContent = siteSections.render<[SiteSettings]>({
  'system-info': (settings: SiteSettings) => (
    <SystemInfoSection
      defaultValues={{
        theme: {
          frontend: settings['theme.frontend'] as 'default' | 'classic',
        },
        SystemName: settings.SystemName,
        Logo: settings.Logo,
        Footer: settings.Footer,
        About: settings.About,
        HomePageContent: settings.HomePageContent,
        ServerAddress: settings.ServerAddress,
        legal: {
          user_agreement: settings['legal.user_agreement'],
          privacy_policy: settings['legal.privacy_policy'],
        },
      }}
    />
  ),
  notice: (settings: SiteSettings) => (
    <NoticeSection defaultValue={settings.Notice ?? ''} />
  ),
  'header-navigation': (settings: SiteSettings) => {
    const headerNavConfig = parseHeaderNavModules(settings.HeaderNavModules)
    const headerNavSerialized = serializeHeaderNavModules(headerNavConfig)
    return (
      <HeaderNavigationSection
        config={headerNavConfig}
        initialSerialized={headerNavSerialized}
      />
    )
  },
  'sidebar-modules': (settings: SiteSettings) => {
    const sidebarConfig = parseSidebarModulesAdmin(settings.SidebarModulesAdmin)
    const sidebarSerialized = serializeSidebarModulesAdmin(sidebarConfig)
    return (
      <SidebarModulesSection
        config={sidebarConfig}
        initialSerialized={sidebarSerialized}
      />
    )
  },
})
