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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { useAuthStore } from '@/stores/auth-store'
import { useIsAdmin } from '@/hooks/use-admin'
import {
  getUserBillingHistory,
  getAllBillingHistory,
  completeOrder,
  isApiSuccess,
} from '../api'
import type { BillingHistoryFilters } from '../types'

export function useBillingHistory(options: { enabled?: boolean } = {}) {
  const { t } = useTranslation()
  const isAdmin = useIsAdmin()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [keyword, setKeyword] = useState('')
  const [filters, setFilters] = useState<BillingHistoryFilters>({})
  const query = useQuery({
    queryKey: [
      'wallet-history',
      userId,
      isAdmin,
      page,
      pageSize,
      keyword,
      filters,
    ],
    enabled: options.enabled ?? true,
    staleTime: 0,
    refetchInterval: options.enabled ? 15000 : false,
    queryFn: async () => {
      const response = isAdmin
        ? await getAllBillingHistory(page, pageSize, keyword, filters)
        : await getUserBillingHistory(page, pageSize, keyword, filters)
      if (!isApiSuccess(response) || !response.data)
        throw new Error(response.message)
      return response.data
    },
  })
  const complete = useMutation({
    mutationFn: async (tradeNo: string) => {
      const response = await completeOrder({ trade_no: tradeNo })
      if (!isApiSuccess(response))
        throw new Error(response.message || t('Failed to complete order'))
    },
    onSuccess: () => {
      toast.success(t('Order completed successfully'))
      void queryClient.invalidateQueries({ queryKey: ['wallet-history'] })
    },
    onError: (error: Error) => toast.error(error.message),
  })
  return {
    records: query.data?.items ?? [],
    total: query.data?.total ?? 0,
    page,
    pageSize,
    keyword,
    filters,
    loading: query.isPending,
    isRefreshing: query.isFetching && !query.isPending,
    error: query.error,
    completing: complete.isPending,
    isAdmin,
    handlePageChange: setPage,
    handlePageSizeChange: (value: number) => {
      setPageSize(value)
      setPage(1)
    },
    handleSearch: (value: string) => {
      setKeyword(value)
      setPage(1)
    },
    handleFilters: (value: BillingHistoryFilters) => {
      setFilters(value)
      setPage(1)
    },
    handlePatchFilters: (patch: Partial<BillingHistoryFilters>) => {
      setFilters((prev) => ({ ...prev, ...patch }))
      setPage(1)
    },
    handleResetAll: () => {
      setKeyword('')
      setFilters({})
      setPage(1)
    },
    handleCompleteOrder: async (tradeNo: string) => {
      try {
        await complete.mutateAsync(tradeNo)
        return true
      } catch {
        return false
      }
    },
    refresh: query.refetch,
  }
}
