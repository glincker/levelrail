// One line per domain from the server's own probe: pass or fail, and the fix.
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, CircleXGlassIcon } from '@thesvg/ui-react'
import type { ProxyDomain } from '../../queries/proxyIntegration'

export function VerifyResults({
  domains,
  managed = false,
}: {
  domains: ProxyDomain[]
  // A managed proxy reads the route files itself: no config to add or reload.
  managed?: boolean
}) {
  const { t } = useTranslation('proxyPage')
  const live = domains.filter((d) => d.reachable).length
  return (
    <div className="space-y-2">
      <p role="status" className="text-sm font-medium">
        {t('software.verified', { live, count: domains.length })}
      </p>
      <ul className="divide-y divide-border rounded-lg bg-card ring-1 ring-border">
        {domains.map((d) => (
          <li key={d.domain} className="flex items-start gap-2 p-2.5 text-sm">
            {d.reachable ? (
              <CircleCheckGlassIcon
                className="mt-0.5 size-4 shrink-0 text-tone-success"
                aria-hidden="true"
              />
            ) : (
              <CircleXGlassIcon
                className="mt-0.5 size-4 shrink-0 text-destructive"
                aria-hidden="true"
              />
            )}
            <div className="min-w-0">
              <p className="font-mono text-xs break-all">{d.domain}</p>
              <p className="text-xs text-muted-foreground">
                {d.reachable
                  ? t('flow.pass')
                  : d.hint || d.diagnosis || d.last_error || t('flow.fail')}
              </p>
              {d.reachable || d.hint ? null : (
                <p className="text-xs">
                  {t(managed ? 'flow.failFixManaged' : 'flow.failFix')}
                </p>
              )}
            </div>
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: b12cfa81ace0
