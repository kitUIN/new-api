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
import { queryOptions } from '@tanstack/react-query'
import { getAllModels, getTagModels } from '../api'

export const channelModelOptions = queryOptions({
  queryKey: ['channel_models'],
  queryFn: getAllModels,
})

export function tagModelOptions(tag: string) {
  return queryOptions({
    queryKey: ['tag-models', tag],
    queryFn: async () => {
      const result = await getTagModels(tag)
      if (!result.success)
        throw new Error(result.message || 'Failed to load tag data')
      return result.data ?? ''
    },
    refetchOnWindowFocus: false,
    retry: false,
  })
}
