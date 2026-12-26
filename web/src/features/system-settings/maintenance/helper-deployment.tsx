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
import type { UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { CopyButton } from '@/components/copy-button'
import type { HelperSettings } from '../lib/codex-helper'

export function HelperDeployment(props: {
  form: UseFormReturn<HelperSettings>
}) {
  const { t } = useTranslation()
  const { register, watch } = props.form
  const enabled = watch('enabled')
  const publicKey = watch('public_key')
  const activeVersion = watch('resolved_version')
  const origin = watch('deployment.origin')
  return (
    <fieldset className='min-w-0 space-y-4 rounded-xl border p-4'>
      <legend className='px-1 font-medium'>
        {t('Windows release settings')}
      </legend>
      <div className='grid gap-4 sm:grid-cols-2'>
        <label className='grid content-start gap-2'>
          {t('Configuration origin')}
          <Input
            required={enabled}
            type='url'
            pattern='https://[^/?#]+'
            placeholder='https://gateway.example.com'
            {...register('deployment.origin')}
          />
          <span className='text-muted-foreground text-xs'>
            {t('HTTPS only, without a path or trailing slash.')}
          </span>
        </label>
        <label className='grid content-start gap-2'>
          {t('Allowed API URLs')}
          <Input
            placeholder={origin || 'https://gateway.example.com'}
            {...register('deployment.api_urls')}
          />
          <span className='text-muted-foreground text-xs'>
            {t(
              'Separate URLs with commas. Defaults to the configuration origin. /v1 is added automatically.'
            )}
          </span>
        </label>
      </div>

      {publicKey ? (
        <div className='grid gap-2'>
          <div className='flex flex-wrap items-center justify-between gap-1'>
            <span>{t('Template public key')}</span>
            <code className='text-muted-foreground text-xs'>
              CODEX_HELPER_PUBLIC_KEY
            </code>
          </div>
          <div className='flex items-center gap-2'>
            <Input
              readOnly
              aria-label={t('Template public key')}
              className='font-mono text-xs'
              value={publicKey}
              onFocus={(e) => e.target.select()}
            />
            <CopyButton value={publicKey} variant='outline' />
          </div>
        </div>
      ) : (
        <p className='bg-muted rounded-lg p-3 text-xs leading-relaxed'>
          {t(
            'Save with downloads off to generate keys, or import existing keys below. Use the public key to build both Windows templates.'
          )}
        </p>
      )}
      <div className='grid gap-4 sm:grid-cols-2'>
        <label className='grid gap-2'>
          {t('GitHub release repository')}
          <Input
            required={enabled}
            maxLength={160}
            placeholder='owner/codex-helper'
            {...register('deployment.repository')}
          />
        </label>
        <label className='grid gap-2'>
          {t('Template version')}
          <Input
            pattern='v?[0-9]+[.][0-9]+[.][0-9]+'
            placeholder='1.0.0'
            {...register('deployment.version')}
          />
          <span className='text-muted-foreground text-xs'>
            {t('Leave blank to use the latest stable release on save.')}
          </span>
          {activeVersion && (
            <span className='text-xs font-medium'>
              {t('Active version: {{version}}', { version: activeVersion })}
            </span>
          )}
        </label>
      </div>
      <details className='group'>
        <summary className='cursor-pointer font-medium'>
          {t('Key import, cache and code signing')}
        </summary>
        <div className='mt-4 grid gap-4 sm:grid-cols-2'>
          <p className='text-muted-foreground text-xs leading-relaxed sm:col-span-2'>
            {t(
              'Leave private fields blank to keep saved keys. Use independent 32-byte keys encoded in Base64.'
            )}
          </p>
          <label className='grid gap-2'>
            {t('Ed25519 signing seed')}
            <Input
              type='password'
              autoComplete='new-password'
              placeholder='Base64'
              {...register('signing_seed')}
            />
          </label>
          <label className='grid gap-2'>
            {t('Grant encryption keys')}
            <Input
              type='password'
              autoComplete='new-password'
              placeholder='k2:Base64,k1:Base64'
              {...register('keys')}
            />
          </label>
          <label className='grid content-start gap-2'>
            {t('Cache Directory')}
            <Input
              placeholder='data/codex-helper'
              {...register('deployment.cache')}
            />
          </label>
          <label className='grid content-start gap-2'>
            {t('Signing adapter file name')}
            <Input placeholder='sign.ps1' {...register('deployment.signer')} />
            <span className='text-muted-foreground text-xs'>
              {t(
                'Install the adapter in codex-helper-signers next to the server executable. Leave blank to skip Windows code signing.'
              )}
            </span>
          </label>
        </div>
      </details>
    </fieldset>
  )
}
