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
import { Code, Plus, Table, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { parseRows, serializeRows, type KeyValueRow } from './key-value-rows'

type KeyValueEditorProps = {
  value: string
  onChange: (value: string) => void
  disabled?: boolean
  keyOptions?: string[]
  valueOptions?: string[]
  addLabel?: string
  deleteLabel?: string
  jsonPlaceholder?: string
  validateJson?: (value: string) => string | undefined
  duplicateError?: (keys: string[]) => string
  keyPlaceholder?: string
  valuePlaceholder?: string
  keyLabel?: string
  valueLabel?: string
  emptyMessage?: string
  template?: Record<string, unknown>
  valueType?: 'string' | 'number' | 'any'
}

function readDraft(text: string) {
  return { text, rows: parseRows(text), duplicates: [] as string[] }
}

export function KeyValueEditor(props: KeyValueEditorProps) {
  const { t } = useTranslation()
  const keyList = useId()
  const valueList = useId()
  const keyLabel = props.keyLabel ?? t('Key')
  const valueLabel = props.valueLabel ?? t('Value')
  const [mode, setMode] = useState<'visual' | 'json'>('visual')
  const [draft, setDraft] = useState(() => readDraft(props.value))
  // Keep uncommitted blank rows and row keys when the parent echoes our text.
  if (draft.text !== props.value) setDraft(readDraft(props.value))
  const rows = draft.rows ?? []
  const duplicateError = draft.duplicates.length
    ? props.duplicateError?.(draft.duplicates)
    : undefined
  const error =
    duplicateError ||
    props.validateJson?.(draft.text) ||
    (draft.rows === null ? t('Invalid JSON format') : undefined)
  const invalidText = Boolean(error && !duplicateError)
  const template = props.template && JSON.stringify(props.template, null, 2)

  function changeRows(next: KeyValueRow[]) {
    const { text, duplicates } = serializeRows(
      next,
      props.valueType ?? 'string'
    )
    // The parent validates JSON on submit. Keep an invalid draft invalid until
    // the conflicting rows are fixed instead of silently committing the last one.
    const value = duplicates.length && props.duplicateError ? '{' : text
    setDraft({ rows: next, text: value, duplicates })
    props.onChange(value)
  }
  function changeText(text: string) {
    setDraft(readDraft(text))
    props.onChange(text)
  }
  function addRow() {
    const id = (rows.at(-1)?.id ?? -1) + 1
    setDraft({ ...draft, rows: [...rows, { id, key: '', value: '' }] })
  }
  return (
    <Tabs
      value={invalidText ? 'json' : mode}
      onValueChange={(value) => {
        if (value === 'json' || value === 'visual') setMode(value)
      }}
    >
      <div className='flex items-center justify-between gap-3'>
        <TabsList>
          <TabsTrigger value='visual' disabled={invalidText}>
            <Table aria-hidden='true' />
            {t('Visual')}
          </TabsTrigger>
          <TabsTrigger value='json' disabled={Boolean(duplicateError)}>
            <Code aria-hidden='true' />
            {t('JSON')}
          </TabsTrigger>
        </TabsList>
        {template && (
          <Button
            type='button'
            variant='link'
            size='sm'
            className='h-auto p-0'
            disabled={props.disabled}
            onClick={() => changeText(template)}
          >
            {t('Fill Template')}
          </Button>
        )}
      </div>
      {error && (
        <Alert variant='destructive'>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <TabsContent value='visual' className='space-y-2'>
        {rows.length > 0 ? (
          <>
            <div className='grid grid-cols-[1fr_1fr_auto] gap-2 text-sm font-medium'>
              <div>{keyLabel}</div>
              <div>{valueLabel}</div>
              <div className='w-8' />
            </div>
            {rows.map((row) => (
              <div key={row.id} className='grid grid-cols-[1fr_1fr_auto] gap-2'>
                <Input
                  value={row.key}
                  aria-label={keyLabel}
                  onChange={(event) =>
                    changeRows(
                      rows.map((item) =>
                        item === row
                          ? { ...item, key: event.target.value }
                          : item
                      )
                    )
                  }
                  placeholder={props.keyPlaceholder ?? keyLabel}
                  disabled={props.disabled}
                  list={props.keyOptions?.length ? keyList : undefined}
                />
                <Input
                  value={row.value}
                  aria-label={valueLabel}
                  onChange={(event) =>
                    changeRows(
                      rows.map((item) =>
                        item === row
                          ? {
                              ...item,
                              value: event.target.value,
                              original: undefined,
                            }
                          : item
                      )
                    )
                  }
                  placeholder={props.valuePlaceholder ?? valueLabel}
                  disabled={props.disabled}
                  list={props.valueOptions?.length ? valueList : undefined}
                />
                <Button
                  type='button'
                  variant='ghost'
                  size='icon'
                  onClick={() =>
                    changeRows(rows.filter((item) => item !== row))
                  }
                  disabled={props.disabled}
                  aria-label={props.deleteLabel ?? t('Delete')}
                >
                  <Trash2 aria-hidden='true' />
                </Button>
              </div>
            ))}
          </>
        ) : (
          <div className='text-muted-foreground flex h-24 items-center justify-center rounded-md border border-dashed text-sm'>
            {props.emptyMessage ??
              t('No mappings configured. Click "Add Row" to get started.')}
          </div>
        )}
        <Button
          type='button'
          variant='outline'
          size='sm'
          className='w-full'
          onClick={addRow}
          disabled={props.disabled}
        >
          <Plus aria-hidden='true' />
          {props.addLabel ?? t('Add Row')}
        </Button>
        {props.keyOptions?.length ? (
          <datalist id={keyList}>
            {props.keyOptions.map((option) => (
              <option key={option} value={option} />
            ))}
          </datalist>
        ) : null}
        {props.valueOptions?.length ? (
          <datalist id={valueList}>
            {props.valueOptions.map((option) => (
              <option key={option} value={option} />
            ))}
          </datalist>
        ) : null}
      </TabsContent>
      <TabsContent value='json'>
        <Textarea
          value={draft.text}
          onChange={(event) => {
            setMode('json')
            changeText(event.target.value)
          }}
          placeholder={props.jsonPlaceholder ?? template ?? '{"key": "value"}'}
          disabled={props.disabled}
          rows={8}
          className='font-mono text-sm'
          aria-label={t('JSON')}
          aria-invalid={invalidText}
        />
      </TabsContent>
    </Tabs>
  )
}

export { KeyValueEditor as JsonEditor }
