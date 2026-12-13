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
import { Controller, type Control } from 'react-hook-form'
import { useQuery } from '@tanstack/react-query'
import { useDebounce } from '@/hooks'
import { useTranslation } from 'react-i18next'
import {
  Combobox,
  ComboboxChip,
  ComboboxChips,
  ComboboxChipsInput,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxItem,
  ComboboxList,
  useComboboxAnchor,
} from '@/components/ui/combobox'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { getUser, searchUsers } from '@/features/users/api'
import { isUserDeleted } from '@/features/users/constants'
import type { ChannelFormValues } from '../../../lib/channel-form'

async function findUsers(keyword: string) {
  const result = await searchUsers({ keyword, page_size: 20 })
  if (!result.success) throw new Error(result.message)
  const matches = result.data?.items ?? []
  const users = matches.filter((user) => !isUserDeleted(user))
  const id = Number(keyword)
  // A short ID can also match many usernames and fall outside the first page.
  if (
    /^\d+$/.test(keyword) &&
    Number.isSafeInteger(id) &&
    id > 0 &&
    (result.data?.total ?? 0) > matches.length &&
    !matches.some((user) => user.id === id)
  ) {
    const exact = await getUser(id)
    if (exact.success && exact.data) users.unshift(exact.data)
  }
  return users.sort((a, b) => Number(b.id === id) - Number(a.id === id))
}

export function ChannelUserAccessSection(props: {
  control: Control<ChannelFormValues>
}) {
  const { t } = useTranslation()
  const id = useId()
  const anchor = useComboboxAnchor()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const keyword = useDebounce(search.trim(), 300)
  const query = useQuery({
    queryKey: ['channel-user-search', keyword],
    queryFn: () => findUsers(keyword),
    enabled: open,
    staleTime: 30_000,
  })
  const loading = keyword !== search.trim() || query.isLoading
  const users = loading ? [] : (query.data ?? [])
  let emptyText = t('No users found')
  if (loading) emptyText = t('Loading...')
  else if (query.isError) emptyText = t('Failed to load users')

  return (
    <Controller
      control={props.control}
      name='disabled_user_ids'
      render={({ field, fieldState }) => (
        <Field data-invalid={fieldState.invalid}>
          <FieldLabel htmlFor={id}>{t('channels.userAccess.title')}</FieldLabel>
          <Combobox
            multiple
            filter={null}
            items={users.map((user) => user.id)}
            value={field.value}
            onValueChange={(ids) => {
              field.onChange(ids)
              setSearch('')
            }}
            inputValue={search}
            onInputValueChange={setSearch}
            open={open}
            onOpenChange={(next) => {
              setOpen(next)
              if (!next) setSearch('')
            }}
          >
            <ComboboxChips ref={anchor}>
              {field.value.map((userId) => (
                <ComboboxChip key={userId}>ID {userId}</ComboboxChip>
              ))}
              <ComboboxChipsInput
                id={id}
                ref={field.ref}
                onBlur={field.onBlur}
                aria-describedby={`${id}-description`}
                aria-invalid={fieldState.invalid}
                placeholder={t('channels.userAccess.search')}
              />
            </ComboboxChips>
            <ComboboxContent anchor={anchor}>
              <ComboboxList>
                {users.map((user) => (
                  <ComboboxItem key={user.id} value={user.id}>
                    <span className='truncate'>{user.username}</span>
                    <span className='text-muted-foreground shrink-0'>
                      ID {user.id}
                    </span>
                  </ComboboxItem>
                ))}
              </ComboboxList>
              <ComboboxEmpty>{emptyText}</ComboboxEmpty>
            </ComboboxContent>
          </Combobox>
          <FieldDescription id={`${id}-description`}>
            {t('channels.userAccess.description')}
          </FieldDescription>
          {fieldState.error && <FieldError errors={[fieldState.error]} />}
        </Field>
      )}
    />
  )
}
