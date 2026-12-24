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
import dayjs from 'dayjs'
import { useQuery } from '@tanstack/react-query'
import {
  ArrowLeft01Icon,
  ArrowRight01Icon,
  RefreshIcon,
  PencilEdit02Icon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { useIsAdmin } from '@/hooks/use-admin'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Empty, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { getLogUserName } from '../lib/utils'
import {
  getRelaySessions,
  SESSION_BATCH_LIMIT,
  SESSION_PAGE_SIZE,
  type RelaySession,
} from '../session-api'
import { SessionChannelDialog } from './dialogs/session-channel-dialog'
import { SessionGroupDialog } from './dialogs/session-group-dialog'

export function ActiveSessions() {
  const { t } = useTranslation()
  const isAdmin = useIsAdmin()
  const userID = useAuthStore((state) => state.auth.user?.id)
  const [page, setPage] = useState(1)
  const [searchInput, setSearchInput] = useState('')
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState<RelaySession | null>(null)
  const [includeLocked, setIncludeLocked] = useState(false)
  const [checked, setChecked] = useState<Map<string, RelaySession>>(new Map())
  const [editing, setEditing] = useState<RelaySession[]>([])
  const query = useQuery({
    queryKey: ['relay-sessions', userID, isAdmin, page, search, includeLocked],
    queryFn: () => getRelaySessions({ isAdmin, page, search, includeLocked }),
    refetchInterval: 15000,
  })
  const matchingLocks = useQuery({
    queryKey: [
      'relay-sessions',
      userID,
      isAdmin,
      'locked',
      search,
      includeLocked,
    ],
    queryFn: () =>
      getRelaySessions({
        isAdmin,
        page: 1,
        search,
        includeLocked,
        lockedOnly: true,
      }),
    enabled: false,
    retry: false,
  })
  const sessions = query.data?.items ?? []
  const total = query.data?.total ?? 0
  const pages = Math.max(1, Math.ceil(total / SESSION_PAGE_SIZE))

  async function selectMatchingLocks() {
    const result = await matchingLocks.refetch()
    if (result.isError || !result.data) {
      toast.error(result.error?.message || t('usageLogs.sessions.loadFailed'))
      return
    }
    const rows = result.data.items
    setChecked(new Map(rows.map((row) => [row.id, row])))
    if (!rows.length) {
      toast.info(t('usageLogs.sessions.noLocks'))
    }
  }

  const locked = sessions.filter((s) => s.channel_id)
  const pageCount = locked.filter((s) => checked.has(s.id)).length
  function toggle(rows: RelaySession[], enabled: boolean) {
    setChecked((previous) => {
      const next = new Map(previous)
      for (const row of rows) {
        if (!enabled) next.delete(row.id)
        else if (next.size < SESSION_BATCH_LIMIT) next.set(row.id, row)
      }
      return next
    })
  }

  return (
    <div className='flex min-w-0 flex-col gap-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <form
          className='flex min-w-0 flex-1 items-center gap-2'
          onSubmit={(event) => {
            event.preventDefault()
            if (matchingLocks.isFetching) return
            setPage(1)
            setSearch(searchInput.trim())
            setChecked(new Map())
          }}
        >
          <Input
            aria-label={t('usageLogs.sessions.search')}
            placeholder={t('usageLogs.sessions.search')}
            value={searchInput}
            onChange={(event) => setSearchInput(event.target.value)}
            className='min-w-0 sm:max-w-sm'
          />
          <Button
            type='submit'
            variant='outline'
            disabled={matchingLocks.isFetching}
          >
            {t('Search')}
          </Button>
        </form>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant='outline'
                size='icon'
                aria-label={t('Refresh')}
                disabled={query.isFetching}
                onClick={() => void query.refetch()}
              />
            }
          >
            <HugeiconsIcon icon={RefreshIcon} />
          </TooltipTrigger>
          <TooltipContent>{t('Refresh')}</TooltipContent>
        </Tooltip>
      </div>
      <div className='text-muted-foreground flex flex-wrap items-center gap-2 text-sm'>
        <span>{t('usageLogs.sessions.count', { count: total })}</span>
        {!includeLocked && (
          <Badge variant='outline'>
            {t('usageLogs.sessions.activeWindow')}
          </Badge>
        )}
        {isAdmin && (
          <label className='inline-flex cursor-pointer items-center gap-2'>
            <Checkbox
              checked={includeLocked}
              disabled={matchingLocks.isFetching}
              onCheckedChange={(value) => {
                setIncludeLocked(value)
                setPage(1)
                setChecked(new Map())
              }}
            />
            {t('usageLogs.sessions.includeLocked')}
          </label>
        )}
        {isAdmin && (
          <div className='flex flex-wrap items-center gap-2 sm:ms-auto'>
            {checked.size > 0 && (
              <Button
                variant='ghost'
                size='sm'
                disabled={matchingLocks.isFetching}
                onClick={() => setChecked(new Map())}
              >
                {t('Clear selection')}
              </Button>
            )}
            <Button
              variant='outline'
              size='sm'
              disabled={
                !total ||
                matchingLocks.isFetching ||
                searchInput.trim() !== search
              }
              onClick={() => void selectMatchingLocks()}
            >
              {matchingLocks.isFetching && <Spinner data-icon='inline-start' />}
              {total > SESSION_BATCH_LIMIT
                ? t('usageLogs.sessions.selectFirstLocks', {
                    count: SESSION_BATCH_LIMIT,
                  })
                : t('usageLogs.sessions.selectMatchingLocks')}
            </Button>
            <Button
              size='sm'
              disabled={!checked.size || matchingLocks.isFetching}
              onClick={() => setEditing(Array.from(checked.values()))}
            >
              {t('usageLogs.sessions.batchChannel', { count: checked.size })}
            </Button>
          </div>
        )}
      </div>
      {query.isError && (
        <p role='alert' className='text-destructive text-sm'>
          {query.error.message || t('usageLogs.sessions.loadFailed')}
        </p>
      )}
      {query.isPending && (
        <div className='flex h-40 items-center justify-center'>
          <Spinner />
        </div>
      )}
      {!query.isPending && !query.isError && sessions.length === 0 && (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>{t('usageLogs.sessions.empty')}</EmptyTitle>
          </EmptyHeader>
        </Empty>
      )}
      {sessions.length > 0 && (
        <Table>
          <TableHeader>
            <TableRow>
              {isAdmin && (
                <TableHead className='w-9'>
                  <Checkbox
                    aria-label={t('usageLogs.sessions.selectPage')}
                    disabled={
                      matchingLocks.isFetching ||
                      locked.length === 0 ||
                      checked.size + locked.length - pageCount >
                        SESSION_BATCH_LIMIT
                    }
                    checked={pageCount > 0 && pageCount === locked.length}
                    indeterminate={pageCount > 0 && pageCount < locked.length}
                    onCheckedChange={(value) => toggle(locked, value)}
                  />
                </TableHead>
              )}
              <TableHead>{t('usageLogs.sessions.session')}</TableHead>
              {isAdmin && (
                <TableHead className='hidden md:table-cell'>
                  {t('User')}
                </TableHead>
              )}
              <TableHead className='hidden md:table-cell'>
                {t('API Key')}
              </TableHead>
              <TableHead className='hidden md:table-cell'>
                {t('Model')}
              </TableHead>
              <TableHead className='hidden md:table-cell'>
                {t('usageLogs.sessions.currentGroup')}
              </TableHead>
              {isAdmin && (
                <TableHead>{t('usageLogs.sessions.lockedChannel')}</TableHead>
              )}
              <TableHead className='hidden md:table-cell'>
                {t('usageLogs.sessions.lastSeen')}
              </TableHead>
              {isAdmin && (
                <TableHead className='text-right'>{t('Actions')}</TableHead>
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            {sessions.map((session) => (
              <TableRow
                key={session.id}
                data-state={checked.has(session.id) ? 'selected' : undefined}
              >
                {isAdmin && (
                  <TableCell>
                    <Checkbox
                      aria-label={session.session_key}
                      disabled={
                        matchingLocks.isFetching ||
                        !session.channel_id ||
                        (checked.size >= SESSION_BATCH_LIMIT &&
                          !checked.has(session.id))
                      }
                      checked={checked.has(session.id)}
                      onCheckedChange={(value) => toggle([session], value)}
                    />
                  </TableCell>
                )}
                <TableCell>
                  <span
                    className='block max-w-36 truncate font-mono text-xs md:max-w-64'
                    title={session.session_key}
                  >
                    {session.session_key}
                  </span>
                  <div className='text-muted-foreground mt-1 flex max-w-36 flex-col gap-1 text-xs md:hidden'>
                    {isAdmin && (
                      <span className='truncate'>
                        {getLogUserName(session)}
                      </span>
                    )}
                    <span className='truncate'>
                      {session.token_name || `#${session.token_id}`}
                    </span>
                    <span className='truncate'>{session.model_name}</span>
                    <span className='text-foreground truncate'>
                      {session.override_group || session.last_group}
                      {session.override_group &&
                        ` · ${t('usageLogs.sessions.manual')}`}
                    </span>
                    <span>
                      {dayjs
                        .unix(session.last_seen_at)
                        .format('MM-DD HH:mm:ss')}
                    </span>
                  </div>
                </TableCell>
                {isAdmin && (
                  <TableCell className='hidden md:table-cell'>
                    <span
                      className='block max-w-40 truncate'
                      title={getLogUserName(session)}
                    >
                      {getLogUserName(session)}
                    </span>
                  </TableCell>
                )}
                <TableCell className='hidden md:table-cell'>
                  <span
                    className='block max-w-40 truncate'
                    title={session.token_name}
                  >
                    {session.token_name || `#${session.token_id}`}
                  </span>
                </TableCell>
                <TableCell className='hidden md:table-cell'>
                  <span
                    className='block max-w-48 truncate'
                    title={session.model_name}
                  >
                    {session.model_name}
                  </span>
                </TableCell>
                <TableCell className='hidden md:table-cell'>
                  <div className='flex flex-col items-start gap-2 md:flex-row md:items-center'>
                    <span
                      className='max-w-20 truncate md:max-w-40'
                      title={session.override_group || session.last_group}
                    >
                      {session.override_group || session.last_group}
                    </span>
                    {session.override_group && (
                      <Badge variant='secondary'>
                        {t('usageLogs.sessions.manual')}
                      </Badge>
                    )}
                  </div>
                </TableCell>
                {isAdmin && (
                  <TableCell>
                    {session.channel_id ? (
                      <div className='flex flex-col items-start gap-1'>
                        <span
                          className='block max-w-28 truncate text-xs md:max-w-48 md:text-sm'
                          title={session.channel_name}
                        >
                          <span className='text-muted-foreground tabular-nums'>
                            #{session.channel_id}
                          </span>{' '}
                          {session.channel_name}
                        </span>
                        {(session.channel_status === 2 ||
                          session.channel_status === 3) && (
                          <Badge variant='destructive'>{t('Disabled')}</Badge>
                        )}
                      </div>
                    ) : (
                      '—'
                    )}
                  </TableCell>
                )}
                <TableCell className='hidden md:table-cell'>
                  {dayjs.unix(session.last_seen_at).format('MM-DD HH:mm:ss')}
                </TableCell>
                {isAdmin && (
                  <TableCell className='text-right'>
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <Button
                            variant='ghost'
                            size='icon'
                            aria-label={
                              session.channel_id
                                ? t('usageLogs.sessions.changeChannel')
                                : t('usageLogs.sessions.changeGroup')
                            }
                            onClick={() => {
                              if (session.channel_id) setEditing([session])
                              else setSelected(session)
                            }}
                          />
                        }
                      >
                        <HugeiconsIcon icon={PencilEdit02Icon} />
                      </TooltipTrigger>
                      <TooltipContent>
                        {session.channel_id
                          ? t('usageLogs.sessions.changeChannel')
                          : t('usageLogs.sessions.changeGroup')}
                      </TooltipContent>
                    </Tooltip>
                  </TableCell>
                )}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <div className='flex items-center justify-end gap-2'>
        <Button
          variant='outline'
          size='icon'
          aria-label={t('Previous page')}
          disabled={page <= 1 || query.isFetching}
          onClick={() => setPage((value) => value - 1)}
        >
          <HugeiconsIcon icon={ArrowLeft01Icon} />
        </Button>
        <span className='min-w-16 text-center text-sm tabular-nums'>
          {page} / {pages}
        </span>
        <Button
          variant='outline'
          size='icon'
          aria-label={t('Next page')}
          disabled={page >= pages || query.isFetching}
          onClick={() => setPage((value) => value + 1)}
        >
          <HugeiconsIcon icon={ArrowRight01Icon} />
        </Button>
      </div>
      {isAdmin && editing.length > 0 && (
        <SessionChannelDialog
          sessions={editing}
          onClose={() => setEditing([])}
          onSaved={() => {
            toggle(editing, false)
            setEditing([])
          }}
        />
      )}
      {isAdmin && selected && (
        <SessionGroupDialog
          key={selected.id}
          session={selected}
          onClose={() => setSelected(null)}
        />
      )}
    </div>
  )
}
