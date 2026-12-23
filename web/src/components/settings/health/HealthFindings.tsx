import { useTranslation } from 'react-i18next'
import { WrenchGlassIcon } from '@thesvg/ui-react'
import { InfoTip, StatusShape } from '@/components/kit'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DockerProblem } from '../DockerProblem'
import type {
  CPHealthFinding,
  CPHealthFix,
} from '../../../queries/controlPlaneHealth'

const MIB = 1 << 20

function formatFinding(f: CPHealthFinding): { value: string; limit: string } {
  switch (f.id) {
    case 'heap':
    case 'wal_size':
    case 'rss':
    case 'telemetry_size':
      return {
        value: `${Math.round(f.value / MIB)} MiB`,
        limit: `${Math.round(f.threshold / MIB)} MiB`,
      }
    case 'db_latency':
      return {
        value: `${f.value.toFixed(1)} ms`,
        limit: `${f.threshold.toFixed(0)} ms`,
      }
    case 'reconcile_pass':
    case 'event_lag':
      return {
        value: `${f.value.toFixed(0)} s`,
        limit: `${f.threshold.toFixed(0)} s`,
      }
    default:
      return { value: f.value.toFixed(0), limit: f.threshold.toFixed(0) }
  }
}

/** HealthFindings lists what needs attention, one row each, with the fix in place. */
export function HealthFindings({
  findings,
  pending,
  onFix,
  checking,
  onRecheck,
}: Readonly<{
  findings: CPHealthFinding[]
  pending: boolean
  onFix: (fix: CPHealthFix) => void
  checking: boolean
  onRecheck: () => void
}>) {
  const { t } = useTranslation('settings', { keyPrefix: 'controlPlaneHealth' })
  const primary = findings.find((f) => f.fix)?.id
  return (
    <section aria-labelledby="cp-findings" className="space-y-2">
      <h2 id="cp-findings" className="text-base font-semibold">
        {t('findingsTitle')}{' '}
        <span className="font-normal text-muted-foreground">
          {t('findingsCount', { count: findings.length })}
        </span>
      </h2>
      <ul className="divide-y divide-border rounded-xl border border-border bg-card">
        {findings.map((f) => {
          const v = formatFinding(f)
          const crit = f.severity === 'crit'
          if (f.id === 'docker_unreachable') {
            return (
              <li key={f.id} className="p-3">
                <DockerProblem
                  error={f.detail}
                  checking={checking}
                  onRecheck={onRecheck}
                />
              </li>
            )
          }
          return (
            <li
              key={f.id}
              className="flex flex-wrap items-center justify-between gap-3 p-3"
            >
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <StatusShape state={crit ? 'failed' : 'degraded'} />
                <span className="sr-only">{t(`severity.${f.severity}`)}</span>
                <span className="text-sm font-medium">
                  {t(`findings.${f.id}.title`)}
                </span>
                <Badge variant={crit ? 'destructive' : 'warning'}>
                  {t('readingChip', { value: v.value, limit: v.limit })}
                </Badge>
                <InfoTip compact>
                  <p>{t(`findings.${f.id}.hint`)}</p>
                  {f.fix ? (
                    <p className="mt-2">
                      {t('fixViaCli')}
                      <code className="block font-mono break-all">
                        {`system health --fix ${f.fix}`}
                      </code>
                    </p>
                  ) : null}
                </InfoTip>
              </div>
              {f.fix ? (
                <Button
                  size="sm"
                  variant={f.id === primary ? 'default' : 'outline'}
                  disabled={pending}
                  onClick={() => {
                    if (f.fix) onFix(f.fix)
                  }}
                >
                  <WrenchGlassIcon size="1.4em" aria-hidden="true" />
                  {t(`fixes.${f.fix}`)}
                </Button>
              ) : null}
            </li>
          )
        })}
      </ul>
    </section>
  )
}

// ref: 4da2ebebb8ca
