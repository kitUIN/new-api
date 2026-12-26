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
import { STORAGE_KEYS } from '../constants'
import type { PlaygroundConfig, ParameterEnabled, Message } from '../types'
import { sanitizeMessagesOnLoad } from './message-utils'

// Never assign legacy, unscoped history to the next person who signs in.
function accountKey(key: string, userId: number) {
  if (!Number.isSafeInteger(userId) || userId <= 0)
    throw new Error('Invalid playground account')
  return `${key}:${userId}`
}

/**
 * Load playground config from localStorage
 */
export function loadConfig(userId: number): Partial<PlaygroundConfig> {
  try {
    const saved = localStorage.getItem(accountKey(STORAGE_KEYS.CONFIG, userId))
    if (saved) {
      return JSON.parse(saved)
    }
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to load config:', error)
  }
  return {}
}

/**
 * Save playground config to localStorage
 */
export function saveConfig(
  userId: number,
  config: Partial<PlaygroundConfig>
): void {
  try {
    localStorage.setItem(
      accountKey(STORAGE_KEYS.CONFIG, userId),
      JSON.stringify(config)
    )
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to save config:', error)
  }
}

/**
 * Load parameter enabled state from localStorage
 */
export function loadParameterEnabled(
  userId: number
): Partial<ParameterEnabled> {
  try {
    const saved = localStorage.getItem(
      accountKey(STORAGE_KEYS.PARAMETER_ENABLED, userId)
    )
    if (saved) {
      const parsed = JSON.parse(saved)
      if (parsed.version === 2) return parsed.parameters
      // Old versions enabled temperature implicitly, before exposing controls.
      return { ...parsed, temperature: false }
    }
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to load parameter enabled:', error)
  }
  return {}
}

/**
 * Save parameter enabled state to localStorage
 */
export function saveParameterEnabled(
  userId: number,
  parameterEnabled: Partial<ParameterEnabled>
): void {
  try {
    localStorage.setItem(
      accountKey(STORAGE_KEYS.PARAMETER_ENABLED, userId),
      JSON.stringify({ version: 2, parameters: parameterEnabled })
    )
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to save parameter enabled:', error)
  }
}

/**
 * Load messages from localStorage
 */
export function loadMessages(userId: number): Message[] | null {
  try {
    const saved = localStorage.getItem(
      accountKey(STORAGE_KEYS.MESSAGES, userId)
    )
    if (saved) {
      const parsed: unknown = JSON.parse(saved)
      if (!Array.isArray(parsed)) {
        return null
      }
      const sanitized = sanitizeMessagesOnLoad(parsed as Message[])
      // Persist sanitized result to avoid re-sanitizing on subsequent loads
      if (sanitized !== parsed) {
        saveMessages(userId, sanitized)
      }
      return sanitized
    }
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to load messages:', error)
  }
  return null
}

/**
 * Save messages to localStorage
 */
export function saveMessages(userId: number, messages: Message[]): void {
  try {
    localStorage.setItem(
      accountKey(STORAGE_KEYS.MESSAGES, userId),
      JSON.stringify(messages)
    )
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to save messages:', error)
  }
}

/**
 * Clear all playground data
 */
export function clearPlaygroundData(userId: number): void {
  try {
    localStorage.removeItem(accountKey(STORAGE_KEYS.CONFIG, userId))
    localStorage.removeItem(accountKey(STORAGE_KEYS.PARAMETER_ENABLED, userId))
    localStorage.removeItem(accountKey(STORAGE_KEYS.MESSAGES, userId))
  } catch (error) {
    // eslint-disable-next-line no-console
    console.error('Failed to clear playground data:', error)
  }
}
