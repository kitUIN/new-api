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
import { useEffect } from 'react'
import { useSystemConfigStore } from '@/stores/system-config-store'
import { useStatus } from './use-status'

// Mount once in the root layout. Consumers only subscribe to the resulting snapshot.
export function useSystemBranding() {
  const { loading } = useStatus()
  const logo = useSystemConfigStore((state) => state.config.logo)
  const loaded = useSystemConfigStore((state) => state.loadedLogoUrl)
  useEffect(() => {
    useSystemConfigStore.getState().setLoading(loading)
  }, [loading])
  useEffect(() => {
    if (!logo || loaded === logo) return
    const image = new Image()
    image.onload = image.onerror = () =>
      useSystemConfigStore.getState().setLoadedLogoUrl(logo)
    image.src = logo
    return () => {
      image.onload = image.onerror = null
    }
  }, [logo, loaded])
}

export function useSystemConfig() {
  const config = useSystemConfigStore((state) => state.config)
  const loading = useSystemConfigStore((state) => state.loading)
  const loaded = useSystemConfigStore((state) => state.loadedLogoUrl)
  return { ...config, loading, logoLoaded: config.logo === loaded && !!loaded }
}
