import { useTranslation } from 'react-i18next'
import {
  GlobeGlassIcon,
  LockGlassIcon,
  PlugGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import type { ReachDomain, ReachPort } from '../../queries/appReach'
import { ReachBadge } from './ReachBadge'

function DomainDetail({ d }: { d: ReachDomain }) {
  const { t } = useTranslation('appReach')
  const parts: string[] = []
  if (d.reach === 'addresses' && d.allowed.length > 0)
    parts.push(d.allowed.join(', '))
  if (d.other_allowed)
    parts.push(t('row.otherAllowed', { count: d.other_allowed }))
  if (d.open_paths.length > 0)
    parts.push(t('row.openPaths', { paths: d.open_paths.join(', ') }))
  if (d.custom_rules) parts.push(t('row.customRules'))
  if (d.wildcard) parts.push(t('row.wildcard'))
  if (d.automatic) parts.push(t('row.automatic'))
  if (parts.length === 0) return null
  return (
    <span className="block text-xs break-words text-muted-foreground">
      {parts.join(' · ')}
    </span>
  )
}

/** One row per domain and published port with its audience. */
export function ReachRows({
  domains,
  ports,
}: {
  domains: ReachDomain[]
  ports: ReachPort[]
}) {
  const { t } = useTranslation('appReach')
  return (
    <ul className="divide-y divide-border">
      {domains.map((d) => (
        <li
          key={d.domain}
          className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-2"
        >
          <span className="flex min-w-0 flex-1 items-start gap-2">
            <GlobeGlassIcon className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span className="min-w-0">
              <span className="font-mono text-sm break-all">{d.domain}</span>
              <DomainDetail d={d} />
            </span>
          </span>
          <span className="flex items-center gap-2">
            {d.sign_in ? (
              <span className="flex items-center gap-1 text-xs text-muted-foreground">
                <LockGlassIcon className="size-3.5" aria-hidden />
                {t('row.signIn')}
              </span>
            ) : null}
            <ReachBadge reach={d.reach} />
          </span>
        </li>
      ))}
      {ports.map((p) => (
        <li
          key={`${p.kind}:${p.port}/${p.protocol}`}
          className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-2"
        >
          <span className="flex min-w-0 flex-1 items-start gap-2">
            <PlugGlassIcon className="mt-0.5 size-4 shrink-0" aria-hidden />
            <span className="min-w-0">
              <span className="font-mono text-sm">
                {t('row.port', { port: p.port, protocol: p.protocol })}
              </span>
              {p.reach === 'addresses' ? (
                <span className="block text-xs break-words text-muted-foreground">
                  {p.allowed.join(', ')}
                </span>
              ) : null}
              {p.skips_firewall ? (
                <span className="flex items-center gap-1 text-xs text-tone-warning">
                  <TriangleAlertGlassIcon
                    className="size-3.5 shrink-0"
                    aria-hidden
                  />
                  {t('row.skips')}
                </span>
              ) : null}
            </span>
          </span>
          <ReachBadge reach={p.reach} />
        </li>
      ))}
    </ul>
  )
}
