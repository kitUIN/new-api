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
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Plus } from 'lucide-react'
import { nanoid } from 'nanoid'
import { useTranslation } from 'react-i18next'
import {
  type CCSwitchProfile,
  type CCSwitchProfiles,
  readCCSwitchProfiles,
} from '@/lib/cc-switch'
import { useCCSwitchForm } from '@/hooks/use-cc-switch-form'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { CCSwitchFields } from '@/components/cc-switch-fields'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { sideDrawerFormClassName } from '@/components/drawer-layout'
import { FormDrawer } from '@/components/form-drawer'
import { getEnabledModels } from '@/features/channels/api'
import { SettingsPageActionsPortal } from '../components/settings-page-context'
import { useSystemOptions } from '../hooks/use-system-options'
import { useUpdateOption } from '../hooks/use-update-option'

type EditorProps = {
  profile?: CCSwitchProfile
  config: CCSwitchProfiles
  pending: boolean
  onClose: () => void
  save: (next: CCSwitchProfiles) => void
}

function ProfileEditor(props: EditorProps) {
  const { t } = useTranslation()
  const form = useCCSwitchForm(props.profile)
  const [name, setName] = useState(props.profile?.name ?? '')
  const [isDefault, setDefault] = useState(
    props.profile
      ? props.config.default_id === props.profile.id
      : props.config.profiles.length === 0
  )
  const { data } = useQuery({
    queryKey: ['cc-switch-enabled-models'],
    queryFn: getEnabledModels,
  })
  const models = (data?.data ?? []).map((model) => ({
    value: model,
    label: model,
  }))
  const duplicate = props.config.profiles.some(
    (p) => p.id !== props.profile?.id && p.name === name.trim()
  )

  const submit = form.handleSubmit((values) => {
    if (!name.trim() || duplicate) return
    const id = props.profile?.id ?? nanoid()
    const next = { ...values, id, name: name.trim() }
    let defaultId = props.config.default_id
    if (isDefault) defaultId = id
    else if (id === defaultId) defaultId = ''
    props.save({
      profiles: props.profile
        ? props.config.profiles.map((p) => (p.id === id ? next : p))
        : [...props.config.profiles, next],
      default_id: defaultId,
    })
  })
  return (
    <FormDrawer
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      title={
        props.profile ? t('Edit CC Switch profile') : t('New CC Switch profile')
      }
      description={t(
        'Codex uses the OpenAI provider name and the Responses API for remote compaction.'
      )}
      formId='cc-profile'
      pending={props.pending}
      className='sm:max-w-lg'
    >
      <form
        id='cc-profile'
        onSubmit={submit}
        className={sideDrawerFormClassName()}
      >
        <div className='space-y-2'>
          <Label htmlFor='cc-profile-name'>{t('Profile name')}</Label>
          <Input
            id='cc-profile-name'
            value={name}
            required
            pattern='.*[^ ].*'
            aria-invalid={duplicate}
            onChange={(event) => setName(event.target.value)}
          />
          {duplicate && (
            <p className='text-destructive text-xs' role='alert'>
              {t('This name is already in use.')}
            </p>
          )}
        </div>
        <CCSwitchFields form={form} models={models} />
        <div className='flex items-center justify-between gap-2 border-t pt-4'>
          <Label htmlFor='cc-default'>
            {t('Use for groups without a profile')}
          </Label>
          <Switch
            id='cc-default'
            checked={isDefault}
            onCheckedChange={setDefault}
          />
        </div>
      </form>
    </FormDrawer>
  )
}

export function CCSwitchProfilesSection(props: {
  profiles: string
  bindings: string
}) {
  const { t } = useTranslation()
  const { isError, isFetching } = useSystemOptions()
  const update = useUpdateOption()
  const [editor, setEditor] = useState<CCSwitchProfile | 'new' | null>(null)
  const [removing, setRemoving] = useState<CCSwitchProfile | null>(null)
  const config = readCCSwitchProfiles(props.profiles)
  const bindings = Object.entries(
    JSON.parse(props.bindings) as Record<string, string>
  )
  const pending = update.isPending || isFetching
  function save(next: CCSwitchProfiles) {
    update.mutate(
      { key: 'CCSwitchProfiles', value: JSON.stringify(next) },
      {
        onSuccess: () => {
          setEditor(null)
          setRemoving(null)
        },
      }
    )
  }
  if (isError) return <p role='alert'>{t('Failed to load settings')}</p>
  return (
    <>
      <SettingsPageActionsPortal>
        <Button size='sm' disabled={pending} onClick={() => setEditor('new')}>
          <Plus className='size-4' />
          {t('New CC Switch profile')}
        </Button>
      </SettingsPageActionsPortal>
      <div className='flex flex-wrap items-baseline justify-between gap-2 text-sm'>
        <p className='text-muted-foreground'>
          {t(
            'Keys use the profile assigned to their group, then the default profile. Users can override these settings during import.'
          )}
        </p>
        <Link
          className='text-primary underline-offset-4 hover:underline'
          to='/group-pricing'
        >
          {t('Group Pricing')}
        </Link>
      </div>
      <div className='divide-y rounded-lg border'>
        {!config.profiles.length && (
          <p className='text-muted-foreground px-4 py-12 text-center text-sm'>
            {t(
              'No CC Switch profiles yet. Create one to prefill Codex imports.'
            )}
          </p>
        )}
        {config.profiles.map((profile) => {
          const groups = bindings
            .filter(([, id]) => id === profile.id)
            .map(([group]) => group)
          return (
            <article
              key={profile.id}
              className='flex flex-wrap items-start justify-between gap-4 p-4 text-sm'
            >
              <div className='min-w-0 space-y-2'>
                <div className='flex flex-wrap items-center gap-2'>
                  <h3 className='font-semibold wrap-anywhere'>
                    {profile.name}
                  </h3>
                  {profile.id === config.default_id && (
                    <Badge>{t('Default')}</Badge>
                  )}
                  <Badge variant='secondary'>{profile.model}</Badge>
                  <Badge variant='outline'>{profile.reasoning_effort}</Badge>
                </div>
                <dl className='text-muted-foreground flex flex-wrap gap-x-6 gap-y-1 text-xs'>
                  {[
                    [
                      t('Context window (tokens)'),
                      profile.context_window?.toLocaleString() ??
                        t('Model default'),
                    ],
                    [
                      t('Auto-compaction threshold (tokens)'),
                      profile.auto_compact_token_limit?.toLocaleString() ??
                        t('Model default'),
                    ],
                    [
                      'WebSocket',
                      profile.websocket ? t('Enabled') : t('Disabled'),
                    ],
                  ].map(([label, value]) => (
                    <div key={label} className='flex gap-2'>
                      <dt>{label}</dt>
                      <dd className='text-foreground tabular-nums'>{value}</dd>
                    </div>
                  ))}
                </dl>
                {groups.length > 0 && (
                  <p className='text-muted-foreground text-xs wrap-anywhere'>
                    {t('Bound groups')} · {groups.join(', ')}
                  </p>
                )}
              </div>
              <div className='flex items-center gap-2'>
                <Button
                  size='sm'
                  variant='outline'
                  disabled={pending}
                  onClick={() => setEditor(profile)}
                >
                  {t('Edit')}
                </Button>
                <Button
                  size='sm'
                  variant='ghost'
                  className='text-destructive'
                  disabled={pending || !!groups.length}
                  title={
                    groups.length
                      ? t(
                          'Unbind this profile in Group Pricing before deleting it.'
                        )
                      : undefined
                  }
                  onClick={() => setRemoving(profile)}
                >
                  {t('Delete')}
                </Button>
              </div>
            </article>
          )
        })}
      </div>
      {editor && (
        <ProfileEditor
          profile={editor === 'new' ? undefined : editor}
          config={config}
          pending={pending}
          onClose={() => setEditor(null)}
          save={save}
        />
      )}
      {removing && (
        <ConfirmDialog
          open
          destructive
          isLoading={pending}
          title={t('Delete CC Switch profile?')}
          desc={removing.name}
          confirmText={t('Delete')}
          onOpenChange={(open) => {
            if (!open) setRemoving(null)
          }}
          handleConfirm={() =>
            save({
              profiles: config.profiles.filter((p) => p.id !== removing.id),
              default_id:
                config.default_id === removing.id ? '' : config.default_id,
            })
          }
        />
      )}
    </>
  )
}
