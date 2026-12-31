import { SkeletonLine } from '@/components/kit'
import { LoadError } from '../LoadError'
import { formatDateTime } from '../../lib/formatDate'
import { useDeployStatements } from '../../queries/deployStatements'
import { useDeployDetailT } from './useDeployDetailT'

const REASONS = [
  'no_access',
  'no_baseline',
  'statements_unavailable',
  'stats_reset',
  'database_unreachable',
]

const ms = (value: number) => (value < 10 ? value.toFixed(2) : value.toFixed(0))

/** Statements that are new or slower since this deploy. */
export function DeployStatementsSection({
  appName,
  deployId,
}: Readonly<{ appName: string; deployId: string }>) {
  const { t } = useDeployDetailT()
  const query = useDeployStatements(appName, deployId)
  if (query.isError)
    return (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  const data = query.data
  if (!data) return <SkeletonLine />
  if (data.databases.length === 0)
    return (
      <p className="text-sm text-muted-foreground">{t('statements.none')}</p>
    )
  const when = (at: string | null) =>
    at ? formatDateTime(new Date(at)) : t('statements.unknownTime')
  return (
    <div className="space-y-4">
      {data.databases.map((d) => (
        <div key={d.database} className="space-y-2">
          <h3 className="text-sm font-medium wrap-anywhere">{d.database}</h3>
          {d.status !== 'ok' ? (
            <p className="text-sm text-muted-foreground">
              {d.reason_code && REASONS.includes(d.reason_code)
                ? t(`statements.reason.${d.reason_code}`)
                : t('statements.reason.unknown')}
            </p>
          ) : (
            <>
              <p className="text-xs text-muted-foreground">
                {t('statements.window', {
                  from: when(d.baseline_at),
                  to: when(d.until_at),
                  total: d.compared,
                  min: data.min_calls,
                })}
              </p>
              {d.statements.length === 0 ? (
                <p className="text-sm">{t('statements.clean')}</p>
              ) : (
                <ul className="divide-y divide-border">
                  {d.statements.map((s) => (
                    <li key={s.id} className="space-y-1 py-2">
                      <code className="block max-h-32 overflow-auto text-xs wrap-anywhere whitespace-pre-wrap">
                        {s.query}
                      </code>
                      <p className="text-xs text-muted-foreground">
                        {s.change === 'slower' && s.before_mean_ms !== null
                          ? t('statements.slower', {
                              before: ms(s.before_mean_ms),
                              after: ms(s.mean_ms),
                              calls: s.calls,
                            })
                          : t(`statements.${s.change}`, {
                              after: ms(s.mean_ms),
                              calls: s.calls,
                              before: t('statements.unknownTime'),
                            })}
                      </p>
                    </li>
                  ))}
                </ul>
              )}
            </>
          )}
        </div>
      ))}
    </div>
  )
}

// ref: 4cb6008dc0b7
