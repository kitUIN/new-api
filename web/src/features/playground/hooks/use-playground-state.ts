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
import { useState, useCallback, useEffect, useRef } from 'react'
import {
  DEFAULT_CONFIG,
  DEFAULT_PARAMETER_ENABLED,
  MESSAGE_STATUS,
} from '../constants'
import {
  loadConfig,
  saveConfig,
  loadParameterEnabled,
  saveParameterEnabled,
  loadMessages,
  saveMessages,
} from '../lib'
import type {
  Message,
  PlaygroundConfig,
  ParameterEnabled,
  PlaygroundParameters,
} from '../types'

/**
 * Main state management hook for playground
 */
export function usePlaygroundState(userId: number) {
  // Load initial state from localStorage
  const [config, setConfig] = useState<PlaygroundConfig>(() => {
    const savedConfig = loadConfig(userId)
    return { ...DEFAULT_CONFIG, ...savedConfig }
  })

  const [parameterEnabled, setParameterEnabled] = useState<ParameterEnabled>(
    () => {
      const saved = loadParameterEnabled(userId)
      return { ...DEFAULT_PARAMETER_ENABLED, ...saved }
    }
  )

  const [messages, setMessages] = useState<Message[]>(() => {
    return loadMessages(userId) || []
  })

  // Update config with automatic save
  const updateConfig = useCallback(
    <K extends keyof PlaygroundConfig>(key: K, value: PlaygroundConfig[K]) => {
      setConfig((prev) => {
        const updated = { ...prev, [key]: value }
        saveConfig(userId, updated)
        return updated
      })
    },
    [userId]
  )

  // Update parameter enabled with automatic save
  const updateParameterEnabled = useCallback(
    (key: keyof ParameterEnabled, value: boolean) => {
      setParameterEnabled((prev) => {
        const updated = { ...prev, [key]: value }
        saveParameterEnabled(userId, updated)
        return updated
      })
    },
    [userId]
  )

  const updateParameters = useCallback(
    (values: PlaygroundParameters, enabled: ParameterEnabled) => {
      setConfig((prev) => {
        const updated = { ...prev, ...values }
        saveConfig(userId, updated)
        return updated
      })
      setParameterEnabled(enabled)
      saveParameterEnabled(userId, enabled)
    },
    [userId]
  )

  // Buffer streaming chunks without serializing the full conversation on each token.
  const pending = useRef<Message[] | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const flush = useCallback(() => {
    clearTimeout(timer.current)
    timer.current = undefined
    if (pending.current) saveMessages(userId, pending.current)
    pending.current = null
  }, [userId])

  useEffect(() => {
    pending.current = messages
    if (messages.at(-1)?.status !== MESSAGE_STATUS.STREAMING) flush()
    else timer.current ??= setTimeout(flush, 500)
  }, [messages, flush])

  useEffect(() => {
    window.addEventListener('pagehide', flush)
    return () => {
      window.removeEventListener('pagehide', flush)
      flush()
    }
  }, [flush])

  const updateMessages = setMessages

  // Clear all messages
  const clearMessages = useCallback(() => {
    updateMessages([])
  }, [updateMessages])

  // Reset config to defaults
  const resetConfig = useCallback(() => {
    setConfig(DEFAULT_CONFIG)
    setParameterEnabled(DEFAULT_PARAMETER_ENABLED)
    saveConfig(userId, DEFAULT_CONFIG)
    saveParameterEnabled(userId, DEFAULT_PARAMETER_ENABLED)
  }, [userId])

  return {
    // State
    config,
    parameterEnabled,
    messages,

    // Actions
    updateConfig,
    updateParameterEnabled,
    updateParameters,
    updateMessages,
    clearMessages,
    resetConfig,
  }
}
