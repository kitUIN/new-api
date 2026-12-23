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
import { useId, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Label } from '@/components/ui/label'
import { MultiSelect } from '@/components/multi-select'
import { getGroups } from '@/features/users/api'
import { setUpstreamAccountGroups } from './api'
import { openAIAccountsKey, setOpenAIUsageGroups } from './openai-api'

export function AccountGroupsDialog(props: {
  providerId?: number
  account: {
    id: number
    account_id: number | string
    groups: string[]
    name?: string
    email?: string | null
  }
  onClose: () => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const client = useQueryClient()
  const [selected, setSelected] = useState(props.account.groups)
  const groups = useQuery({
    queryKey: ['upstream-usage-groups'],
    queryFn: () => getGroups(),
  })
  const save = useMutation({
    mutationFn: () =>
      props.providerId === undefined
        ? setOpenAIUsageGroups(props.account.id, selected)
        : setUpstreamAccountGroups(
            props.providerId,
            props.account.id,
            selected
          ),
    onSuccess: () => {
      if (props.providerId === undefined)
        void client.invalidateQueries({ queryKey: openAIAccountsKey })
      void client.invalidateQueries({ queryKey: ['upstream-usage'] })
      void client.invalidateQueries({ queryKey: ['group-upstream-usage'] })
      props.onClose()
    },
    onError: handleServerError,
  })
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) props.onClose()
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('upstreamUsage.bindGroups')}</DialogTitle>
          <DialogDescription className='break-all'>
            {t('upstreamUsage.localId')} #{props.account.id} ·{' '}
            {props.account.name ||
              props.account.email ||
              t('upstreamUsage.accountLabel', { id: props.account.account_id })}
          </DialogDescription>
        </DialogHeader>
        {props.providerId === undefined && (
          <p className='text-muted-foreground text-sm'>
            {t('openaiReset.groupHint')}
          </p>
        )}
        <Label htmlFor={id}>{t('Groups')}</Label>
        <MultiSelect
          id={id}
          disabled={save.isPending || groups.isLoading}
          selected={selected}
          onChange={setSelected}
          options={[
            ...new Set([...(groups.data?.data ?? []), ...props.account.groups]),
          ].map((group) => ({ label: group, value: group }))}
          placeholder={t('upstreamUsage.bindGroups')}
        />
        {groups.isError && (
          <Button variant='outline' onClick={() => void groups.refetch()}>
            {t('Retry')}
          </Button>
        )}
        <DialogFooter>
          <Button
            variant='outline'
            disabled={save.isPending}
            onClick={props.onClose}
          >
            {t('Cancel')}
          </Button>
          <Button
            disabled={save.isPending || groups.isLoading || groups.isError}
            onClick={() => save.mutate()}
          >
            {t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
