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
import { useEffect, useState } from 'react'
import {
  OpenAI,
  Claude,
  Anthropic,
  Google,
  Gemini,
  Azure,
  OpenRouter,
  DeepSeek,
  Qwen,
  Grok,
  Mistral,
  Ollama,
  Meta,
  Moonshot,
  Zhipu,
  XAI,
  Doubao,
} from '@lobehub/icons'

const commonIcons: Record<string, unknown> = {
  OpenAI,
  Claude,
  Anthropic,
  Google,
  Gemini,
  Azure,
  OpenRouter,
  DeepSeek,
  Qwen,
  Grok,
  Mistral,
  Ollama,
  Meta,
  Moonshot,
  Zhipu,
  XAI,
  Doubao,
}

interface IconProps {
  name: string
  size: number
}

function fallback({ name, size }: IconProps) {
  return (
    <span
      aria-hidden='true'
      className='bg-muted text-muted-foreground inline-flex shrink-0 items-center justify-center rounded-full text-xs font-medium'
      style={{ width: size, height: size }}
    >
      {name.charAt(0).toUpperCase() || '?'}
    </span>
  )
}

// Restrict the import context to the package's provider entry points. Loading
// an uncommon icon should not require the rest of the catalog.
function DeferredIcon(props: IconProps & { provider: string }) {
  const [icon, setIcon] = useState<{ component: unknown }>()
  useEffect(() => {
    let active = true
    void import(
      /* webpackInclude: /[\\/]es[\\/][A-Z][A-Za-z0-9]*[\\/]index\.js$/ */
      `@lobehub/icons/es/${props.provider}/index.js`
    )
      .then((module) => {
        if (active) setIcon({ component: module.default })
      })
      .catch(() => {
        /* Keep initials for unknown providers or offline chunks. */
      })
    return () => {
      active = false
    }
  }, [props.provider])
  return icon ? renderIcon(props, icon.component) : fallback(props)
}

/**
 * Parse a property value from string to appropriate type
 * @param raw - Raw string value
 * @returns Parsed value (boolean, number, or string)
 */
function parseValue(raw: string | undefined | null): string | number | boolean {
  if (raw == null) return true

  let v = String(raw).trim()

  // Remove curly braces
  if (v.startsWith('{') && v.endsWith('}')) {
    v = v.slice(1, -1).trim()
  }

  // Remove quotes
  if (
    (v.startsWith('"') && v.endsWith('"')) ||
    (v.startsWith("'") && v.endsWith("'"))
  ) {
    return v.slice(1, -1)
  }

  // Boolean
  if (v === 'true') return true
  if (v === 'false') return false

  // Number
  if (/^-?\d+(?:\.\d+)?$/.test(v)) return Number(v)

  // Return as string
  return v
}

export function LobeIcon(props: IconProps & { provider: string }) {
  if (Object.hasOwn(commonIcons, props.provider))
    return renderIcon(props, commonIcons[props.provider])
  if (!/^[A-Z][A-Za-z0-9]*$/.test(props.provider)) return fallback(props)
  return <DeferredIcon key={props.provider} {...props} />
}

function renderIcon({ name, size }: IconProps, base: unknown) {
  const segments = name.split('.')
  const variant = segments[1]
  const hasVariant = !!variant && !!base && Object.hasOwn(base, variant)
  const component = hasVariant
    ? (base as Record<string, unknown>)[variant]
    : base
  if (
    !component ||
    (typeof component !== 'function' && typeof component !== 'object')
  )
    return fallback({ name, size })
  const IconComponent = component as React.ComponentType<
    Record<string, unknown>
  >
  const propStartIndex =
    hasVariant || (variant && /^[A-Z]/.test(variant)) ? 2 : 1

  // Parse chained properties (e.g., "type={'platform'}", "shape='square'")
  const props: Record<string, string | number | boolean> = {}

  for (let i = propStartIndex; i < segments.length; i++) {
    const seg = segments[i]
    if (!seg) continue

    const eqIdx = seg.indexOf('=')
    if (eqIdx === -1) {
      props[seg.trim()] = true
      continue
    }

    const key = seg.slice(0, eqIdx).trim()
    const valRaw = seg.slice(eqIdx + 1).trim()
    props[key] = parseValue(valRaw)
  }

  // Set size if not explicitly specified in the string
  if (props.size == null && size != null) {
    props.size = size
  }

  return <IconComponent {...props} />
}
