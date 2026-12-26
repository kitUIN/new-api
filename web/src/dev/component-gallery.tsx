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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Toaster } from '@/components/ui/sonner'
import { CompactDateTimeRangePicker } from '@/components/compact-date-time-range-picker'
import { CompactPagination } from '@/components/compact-pagination'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import { FormDrawer } from '@/components/form-drawer'
import { OptionCombobox } from '@/components/option-combobox'
import { SearchInput } from '@/components/search-input'
import { TruncatedText } from '@/components/truncated-text'
import { UserIdentity } from '@/components/user-identity'

export default function ComponentGallery() {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')
  const [model, setModel] = useState('')
  const [range, setRange] = useState<{ start?: Date; end?: Date }>({})
  const [page, setPage] = useState(1)
  const [confirm, setConfirm] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [name, setName] = useState('example')
  const [draft, setDraft] = useState('')
  const [pending, setPending] = useState(false)
  const samples = [
    [
      'UserIdentity',
      <UserIdentity username='example' displayName={name} userId={128} />,
    ],
    [
      'TruncatedText',
      <TruncatedText text='example.example.example.example.example.example' />,
    ],
    [
      'SearchInput',
      <SearchInput
        value={search}
        onClear={() => setSearch('')}
        onChange={(event) => setSearch(event.target.value)}
        placeholder={t('Search')}
      />,
    ],
    [
      'OptionCombobox',
      <OptionCombobox
        options={[
          { value: 'a', label: 'Model A' },
          { value: 'b', label: 'Model B' },
        ]}
        value={model}
        onValueChange={setModel}
        placeholder={t('Select Model')}
      />,
    ],
    [
      'CompactDateTimeRangePicker',
      <CompactDateTimeRangePicker {...range} onChange={setRange} />,
    ],
    [
      'CompactPagination',
      <CompactPagination page={page} pageCount={3} onPageChange={setPage} />,
    ],
    [
      'CopyButton',
      <CopyButton value={name} tooltip={t('Copy to clipboard')} />,
    ],
    [
      'ConfirmDialog',
      <Button variant='destructive' onClick={() => setConfirm(true)}>
        {t('Delete')}
      </Button>,
    ],
    [
      'FormDrawer',
      <Button
        onClick={() => {
          setDraft(name)
          setDrawer(true)
        }}
      >
        {t('Edit')}
      </Button>,
    ],
  ] as const
  return (
    <main className='mx-auto max-w-4xl space-y-5 p-5'>
      <h1 className='text-xl font-semibold'>{t('Component gallery')}</h1>
      <div className='grid gap-4 md:grid-cols-2'>
        {samples.map(([label, sample]) => (
          <section
            key={label}
            className='bg-card min-w-0 space-y-4 rounded-xl border p-4'
          >
            <h2 className='text-muted-foreground font-mono text-sm'>{label}</h2>
            {sample}
          </section>
        ))}
      </div>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        destructive
        title={t('Are you sure?')}
        desc={name}
        confirmText={t('Delete')}
        handleConfirm={() => {
          setName('example')
          setConfirm(false)
        }}
      />
      <FormDrawer
        open={drawer}
        onOpenChange={setDrawer}
        formId='demo'
        title={t('Edit')}
        description={t('Name')}
        pending={pending}
      >
        <form
          id='demo'
          className='flex-1 px-4'
          onSubmit={(event) => {
            event.preventDefault()
            setPending(true)
            setTimeout(() => {
              setName(draft.trim() || name)
              setPending(false)
              setDrawer(false)
            }, 750)
          }}
        >
          <Input
            aria-label={t('Name')}
            name='name'
            value={draft}
            onChange={(event) => setDraft(event.currentTarget.value)}
            required
            disabled={pending}
          />
        </form>
      </FormDrawer>
      <Toaster />
    </main>
  )
}
