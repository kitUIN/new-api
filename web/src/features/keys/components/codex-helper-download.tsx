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
import {
  useIsMutating,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { Download, LoaderCircle } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useStatus } from '@/hooks/use-status'
import { Button } from '@/components/ui/button'
import { downloadCodexHelper } from '../api'
import { detectHelperArch } from '../lib/codex-helper'

const mutationKey = ['codex-helper', 'quick-setup']

export function QuickSetupDownload(props: { compact?: boolean }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const config = status?.codex_helper
  const queryClient = useQueryClient()
  // The guide can be collapsed or expanded while a download is in progress.
  const busy = useIsMutating({ mutationKey }) > 0
  const download = useMutation({
    mutationKey,
    retry: false,
    mutationFn: async (url: string) => {
      const arch = await detectHelperArch(navigator)
      await downloadCodexHelper(url, arch)
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['keys'] })
      void queryClient.invalidateQueries({
        queryKey: ['dashboard', 'overview', 'api-keys'],
      })
      toast.success(
        t('API key created. Run the downloaded EXE and do not share it.')
      )
    },
    onError: (error) => {
      if (error.message === 'key_limit_reached') {
        toast.error(
          t(
            'API key limit reached. Free up a slot on the API Keys page before downloading.'
          )
        )
      } else if (error.message === 'access_denied') {
        toast.error(
          t(
            'Download failed. Check group access and default model availability.'
          )
        )
      } else {
        toast.error(
          t(
            'Could not download the Windows installer. Check your connection and try again.'
          )
        )
      }
    },
  })

  if (!config?.quick_setup) return null
  const hint = t(
    'Creates an API key and downloads your personal Windows installer.'
  )
  const button = (
    <Button
      type='button'
      size={props.compact ? 'sm' : 'default'}
      className={props.compact ? 'h-8' : 'h-10 px-4'}
      title={hint}
      disabled={busy || download.isPending}
      aria-busy={busy}
      onClick={() => download.mutate(config.url)}
    >
      {busy ? (
        <LoaderCircle className='motion-safe:animate-spin' aria-hidden />
      ) : (
        <Download aria-hidden />
      )}
      {busy ? t('Preparing download…') : t('One-click setup')}
    </Button>
  )
  if (props.compact) return button
  return (
    <div className='bg-background/75 flex flex-col gap-3 rounded-xl border p-3 shadow-xs sm:flex-row sm:items-center sm:justify-between'>
      <div className='min-w-0 space-y-1'>
        <p className='text-sm font-medium wrap-anywhere'>
          {t('ChatGPT for Windows')} · {config.model}
        </p>
        <p className='text-muted-foreground text-xs leading-relaxed'>{hint}</p>
      </div>
      {button}
    </div>
  )
}
