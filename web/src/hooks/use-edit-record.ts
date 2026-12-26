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
import { useId } from 'react'
import { queryOptions, useQuery } from '@tanstack/react-query'

type RecordReader<T> = (id: number) => Promise<{
  success: boolean
  message?: string
  data?: T
}>

// One snapshot per open editor. Invalidation, focus and reconnect must not
// reinitialize a draft. Closing the editor releases the snapshot immediately.
export function editRecordOptions<T extends { id: number }>(
  session: string,
  id: number | undefined,
  read: RecordReader<T>
) {
  const readRecord = async () => {
    if (id === undefined) throw new Error('Missing record ID')
    const result = await read(id)
    if (!result.success || result.data?.id !== id) {
      throw new Error(result.message || 'Failed to load')
    }
    return result.data
  }
  return queryOptions({
    queryKey: ['edit-record', session, id],
    enabled: id !== undefined,
    staleTime: 'static',
    gcTime: 0,
    retry: false,
    queryFn: readRecord,
  })
}

export function useEditRecord<T extends { id: number }>(
  id: number | undefined,
  read: RecordReader<T>
) {
  return useQuery(editRecordOptions(useId(), id, read))
}
