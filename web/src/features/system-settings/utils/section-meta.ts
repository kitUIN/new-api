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
import type { ReactNode } from 'react'
import type { TFunction } from 'i18next'

// Route guards and the sidebar import this data without loading any form code.
export function createSectionMeta<Id extends string>(
  path: string,
  titles: Record<Id, string>,
  defaultSection: NoInfer<Id>
) {
  const sectionIds = Object.keys(titles) as Id[]
  const getSectionMeta = (id: Id) => ({
    id,
    titleKey: Object.hasOwn(titles, id) ? titles[id] : titles[defaultSection],
  })
  function getSectionNavItems(t: TFunction) {
    return sectionIds.map((id) => ({
      title: t(titles[id]),
      url: `/system-settings/${path}/${id}`,
    }))
  }
  // Require a renderer for each registered ID at compile time.
  function render<Args extends unknown[]>(
    builders: Record<Id, (...args: Args) => ReactNode>
  ) {
    return (id: Id, ...args: Args) =>
      builders[Object.hasOwn(builders, id) ? id : defaultSection](...args)
  }
  return {
    sectionIds,
    defaultSection,
    getSectionMeta,
    getSectionNavItems,
    render,
  }
}
