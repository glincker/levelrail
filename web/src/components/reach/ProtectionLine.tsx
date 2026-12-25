import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import {
  useFirewallProtection,
  type FirewallProtection,
} from '../../queries/appReach'

function sentences(p: FirewallProtection, t: TFunction<'appReach'>): string[] {
  const guards =
    p.rules_enabled > 0 || p.bot_protection || p.auto_bans || p.attack_mode
  const out = [
    guards
      ? t('protection.webOn', { count: p.rules_enabled })
      : t('protection.webIdle'),
  ]
  const host = p.host_firewall
  if (p.in_container) out.push(t('protection.hostContainer'))
  else if (!host.supported) {
    if (p.os === 'darwin') out.push(t('protection.hostMac'))
    else if (p.os === 'windows') out.push(t('protection.hostWindows'))
    else out.push(t('protection.hostOther'))
  } else if (!host.active) out.push(t('protection.hostOff'))
  else if (host.managed) out.push(t('protection.hostUfw'))
  else out.push(t('protection.hostForeign', { backend: host.backend }))
  if (p.managed_vm) out.push(t('protection.managedVm'))
  else if (p.local_instance) out.push(t('protection.localInstance'))
  else out.push(t(`protection.clients.${p.client_addresses}`))
  if (p.open_ports > 0)
    out.push(t('protection.openPorts', { count: p.open_ports }))
  return out
}

/** One short paragraph on what guards this install. Silent while loading or on error. */
export function ProtectionLine() {
  const { t } = useTranslation('appReach')
  const { data } = useFirewallProtection()
  if (!data) return null
  return (
    <p className="flex items-start gap-2 rounded-lg bg-tone-info-soft px-3 py-2 text-sm">
      <ShieldCheckGlassIcon className="mt-0.5 size-4 shrink-0" aria-hidden />
      <span>{sentences(data, t).join(' ')}</span>
    </p>
  )
}
