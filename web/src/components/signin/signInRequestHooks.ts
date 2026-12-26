import { useEffect, useState } from 'react'
import type { TFunction } from 'i18next'
import { parseDeviceLabel } from '../../lib/signInRequest'
import type {
  SignInApprovalRequest,
  SignInClientName,
} from '../../queries/signIn'

export function useNow(active: boolean): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!active) return
    const id = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [active])
  return now
}

const CLIENT_NAMES = {
  edge: 'Edge',
  opera: 'Opera',
  firefox: 'Firefox',
  chrome: 'Chrome',
  safari: 'Safari',
  curl: 'curl',
} satisfies Partial<Record<SignInClientName, string>>

/** Who is asking, by the client name the server recognised, else by its label. */
export function deviceTitle(
  request: Pick<SignInApprovalRequest, 'user_agent' | 'client_name'>,
  t: TFunction<'signIn'>,
): string {
  const info = parseDeviceLabel(request.user_agent)
  const client = request.client_name
  if (client === 'cli' || info.kind === 'cli') return t('request.deviceCli')
  if (client === 'mcp' || info.kind === 'mcp') return t('request.deviceMcp')
  const name =
    client === 'desktop'
      ? t('request.deviceDesktop')
      : client
        ? CLIENT_NAMES[client]
        : info.browser
  if (name) return info.os ? `${name}, ${info.os}` : name
  return info.os
    ? t('request.deviceUnknownOn', { os: info.os })
    : t('request.deviceUnknown')
}
