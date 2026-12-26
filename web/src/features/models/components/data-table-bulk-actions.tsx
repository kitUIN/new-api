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
import { useState, useTransition } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { type Table } from '@tanstack/react-table'
import { Power, PowerOff, Trash2, Copy } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { DataTableBulkActions as BulkActionsToolbar } from '@/components/data-table'
import { TableActionButton } from '@/components/data-table/action-button'
import {
  handleBatchEnableModels,
  handleBatchDisableModels,
  handleBatchDeleteModels,
} from '../lib'
import type { Model } from '../types'

interface DataTableBulkActionsProps<TData> {
  table: Table<TData>
}

export function DataTableBulkActions<TData>({
  table,
}: DataTableBulkActionsProps<TData>) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [isDeleting, startDelete] = useTransition()
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false)

  const selectedRows = table.getFilteredSelectedRowModel().rows
  const selectedIds = selectedRows.reduce<number[]>((ids, row) => {
    const id = (row.original as Model).id

    if (typeof id === 'number') {
      ids.push(id)
    }

    return ids
  }, [])

  const selectedModels = selectedRows.map((row) => row.original as Model)

  const handleClearSelection = () => {
    table.resetRowSelection()
  }

  const handleEnableAll = () => {
    handleBatchEnableModels(selectedIds, queryClient, handleClearSelection)
  }

  const handleDisableAll = () => {
    handleBatchDisableModels(selectedIds, queryClient, handleClearSelection)
  }

  const handleDeleteAll = () => {
    startDelete(async () => {
      await handleBatchDeleteModels(selectedIds, queryClient, () => {
        setShowDeleteConfirm(false)
        handleClearSelection()
      })
    })
  }

  const { copyToClipboard } = useCopyToClipboard({
    successMessage: t('Model names copied to clipboard'),
    errorMessage: t('Failed to copy model names'),
  })
  const handleCopyNames = () => {
    void copyToClipboard(selectedModels.map((m) => m.model_name).join(','))
  }

  return (
    <>
      <BulkActionsToolbar table={table} entityName={t('Models')}>
        <TableActionButton
          variant='outline'
          label={t('Enable selected models')}
          icon={Power}
          onClick={handleEnableAll}
        />
        <TableActionButton
          variant='outline'
          label={t('Disable selected models')}
          icon={PowerOff}
          onClick={handleDisableAll}
        />
        <TableActionButton
          variant='outline'
          label={t('Copy model names')}
          icon={Copy}
          onClick={handleCopyNames}
        />
        <TableActionButton
          variant='destructive'
          label={t('Delete selected models')}
          icon={Trash2}
          onClick={() => setShowDeleteConfirm(true)}
        />
      </BulkActionsToolbar>

      <ConfirmDialog
        open={showDeleteConfirm}
        onOpenChange={setShowDeleteConfirm}
        destructive
        isLoading={isDeleting}
        title={t('Delete Models?')}
        desc={
          <>
            {t(
              'Are you sure you want to delete {{count}} model(s)? This action cannot be undone.',
              { count: selectedIds.length }
            )}
          </>
        }
        handleConfirm={handleDeleteAll}
        confirmText={t('Delete')}
      />
    </>
  )
}
