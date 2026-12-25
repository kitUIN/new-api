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
import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useAuthStore } from '@/stores/auth-store'
import { ROLE } from '@/lib/roles'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogTrigger,
} from '@/components/ui/dialog'
import { FieldGroup, Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { RouteSection } from '@/features/usage-logs/components/dialogs/route-section'
import { previewRoute } from '../api'

export function RoutePreviewDialog() {
  const { t } = useTranslation()
  const isRoot = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const [client, setClient] = useState('default')
  const preview = useMutation({ mutationFn: previewRoute, retry: false })
  if (!isRoot) return null

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    preview.mutate({
      token_id: Number(fields.get('token_id')),
      model: String(fields.get('model')).trim(),
      session_id: String(fields.get('session_id')).trim() || undefined,
      client,
    })
  }

  const result = preview.data?.data
  const decision = result?.route.decision
  return (
    <Dialog
      onOpenChange={(open) => {
        if (!open) {
          preview.reset()
          setClient('default')
        }
      }}
    >
      <DialogTrigger
        render={<Button type='button' size='sm' variant='outline' />}
      >
        {t('routing.preview')}
      </DialogTrigger>
      <DialogContent className='max-h-[85dvh] overflow-y-auto sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>{t('routing.preview')}</DialogTitle>
          <DialogDescription>{t('routing.hint')}</DialogDescription>
        </DialogHeader>
        <form
          onSubmit={submit}
          onChange={() => preview.reset()}
          autoComplete='off'
        >
          <FieldGroup className='gap-4'>
            <Field>
              <FieldLabel htmlFor='preview-token'>
                {t('routing.token')}
              </FieldLabel>
              <Input
                id='preview-token'
                name='token_id'
                type='number'
                min={1}
                required
              />
            </Field>
            <Field>
              <FieldLabel htmlFor='preview-model'>{t('Model')}</FieldLabel>
              <Input id='preview-model' name='model' maxLength={255} required />
            </Field>
            <Field>
              <FieldLabel htmlFor='preview-session'>
                {t('routing.session')}
              </FieldLabel>
              <Input id='preview-session' name='session_id' maxLength={64} />
            </Field>
            <Field>
              <FieldLabel id='preview-client'>{t('routing.client')}</FieldLabel>
              <ToggleGroup
                aria-labelledby='preview-client'
                value={[client]}
                variant='outline'
                size='sm'
                className='flex-wrap'
                onValueChange={(values) => {
                  if (values[0]) {
                    setClient(values[0])
                    preview.reset()
                  }
                }}
              >
                <ToggleGroupItem value='default'>
                  {t('Default')}
                </ToggleGroupItem>
                <ToggleGroupItem value='codex'>Codex</ToggleGroupItem>
                <ToggleGroupItem value='claude_code'>
                  Claude Code
                </ToggleGroupItem>
              </ToggleGroup>
            </Field>
            <Button type='submit' disabled={preview.isPending}>
              {preview.isPending && <Spinner data-icon='inline-start' />}
              {t('routing.run')}
            </Button>
          </FieldGroup>
        </form>
        <div aria-live='polite' className='flex flex-col gap-3'>
          {(preview.isError || preview.data?.success === false) && (
            <Alert variant='destructive'>
              <AlertDescription>
                {preview.data?.message || t('Request failed')}
              </AlertDescription>
            </Alert>
          )}
          {result && decision && (
            <>
              {preview.data?.success && (
                <div className='flex flex-wrap items-center gap-2'>
                  <Badge>{decision.actual_group}</Badge>
                  {result.ratio && (
                    <Badge variant='secondary'>
                      {result.ratio.GroupRatio}×
                    </Badge>
                  )}
                  {decision.upstream_model && (
                    <span className='break-all'>
                      {result.route.model} → {decision.upstream_model}
                    </span>
                  )}
                </div>
              )}
              <RouteSection
                isAdmin
                billed={false}
                group={decision.actual_group}
                model={result.route.model}
                other={{
                  group_route: result.group_route,
                  admin_info: {
                    channel_route: result.channel_route,
                    route_decision: decision,
                  },
                }}
              />
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
