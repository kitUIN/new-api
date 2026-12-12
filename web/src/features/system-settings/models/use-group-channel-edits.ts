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
import { useCallback, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { setGroupChannels } from '../api'
import {
  prepareChannelEdits,
  syncChannelEdits,
  type GroupChannelDraft,
  type GroupChannelEdits,
  type GroupChannelSettings,
} from './group-channel-draft'

type Binding = {
  id: string
  group: string
  channels: Parameters<typeof setGroupChannels>[1]
}

export function useGroupChannelEdits<T extends GroupChannelSettings>(
  saveSettings: (values: T) => Promise<void>
) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [edits, setEdits] = useState<GroupChannelEdits>(() => new Map())
  const syncRows = useCallback(
    (groups: Parameters<typeof syncChannelEdits>[1]) => {
      setEdits((current) => syncChannelEdits(current, groups))
    },
    []
  )
  const change = useCallback(
    (id: string, group: string, rows: GroupChannelDraft[]) => {
      setEdits((current) => new Map(current).set(id, { group, rows }))
    },
    []
  )

  const save = useMutation({
    mutationFn: async (input: { values?: T; bindings: Binding[] }) => {
      // The API only accepts persisted standard billing groups.
      if (input.values) await saveSettings(input.values)
      const saved = new Set<string>()
      try {
        for (const binding of input.bindings) {
          await setGroupChannels(binding.group, binding.channels)
          saved.add(binding.id)
        }
      } catch {
        const failed = input.bindings[saved.size]
        toast.error(`${failed.group}: ${t('Failed to save channel selection')}`)
        return
      } finally {
        if (saved.size) {
          await Promise.all(
            ['channel-group-bindings', 'channels', 'pricing', 'groups'].map(
              (key) => queryClient.invalidateQueries({ queryKey: [key] })
            )
          )
          // Retain failed and not-yet-submitted drafts for a retry.
          setEdits((current) => {
            const next = new Map(current)
            for (const id of saved) next.delete(id)
            return next
          })
        }
      }
      if (saved.size) toast.success(t('Channel selection saved'))
    },
  })

  function submit(values: T) {
    const plan = prepareChannelEdits(edits, values)
    if (!plan.success) {
      toast.error(t('groupChannels.checkGroup', { group: plan.group }))
      return
    }
    save.mutate({ values, bindings: plan.bindings })
  }

  return {
    edits,
    change,
    syncRows,
    submit,
    isSaving: save.isPending,
    saveSingle: (binding: Binding) => save.mutate({ bindings: [binding] }),
  }
}

export type GroupChannelEditorState = Pick<
  ReturnType<typeof useGroupChannelEdits>,
  'edits' | 'change' | 'syncRows' | 'isSaving' | 'saveSingle'
>
