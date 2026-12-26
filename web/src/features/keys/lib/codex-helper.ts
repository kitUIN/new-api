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
export type HelperArch = 'x64' | 'arm64'

type BrowserInfo = Pick<Navigator, 'userAgent' | 'platform'> & {
  userAgentData?: {
    getHighEntropyValues?: (
      hints: string[]
    ) => Promise<{ architecture?: string }>
  }
}

export async function detectHelperArch(
  browser: BrowserInfo
): Promise<HelperArch> {
  try {
    const hints = await browser.userAgentData?.getHighEntropyValues?.([
      'architecture',
    ])
    const arch = hints?.architecture?.toLowerCase()
    if (arch === 'arm' || arch === 'arm64' || arch === 'aarch64') return 'arm64'
    if (arch === 'x86' || arch === 'x86_64' || arch === 'x64') return 'x64'
  } catch {
    // Client hints may be unavailable or blocked by the site's permissions policy.
  }
  return /\b(arm64|aarch64|armv8l?)\b/i.test(
    `${browser.platform} ${browser.userAgent}`
  )
    ? 'arm64'
    : 'x64'
}

export async function isHelperFile(status: number, type: string, data: Blob) {
  return (
    status === 200 &&
    type.split(';')[0].trim().toLowerCase() === 'application/octet-stream' &&
    data instanceof Blob &&
    data.size > 4096 &&
    (await data.slice(0, 2).text()) === 'MZ'
  )
}
