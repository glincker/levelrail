import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { CopyButton } from '@/components/ui/copy-button'
import { Skeleton } from '@/components/ui/skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import type {
  AlertKindGroup,
  MaintenancePlan,
  PlannedRun,
} from '../../queries/scheduledMaintenance'

interface PlannedSchedule {
  key: string
  first: PlannedRun
  runs: number
}

// A five-minute job would fill the list, so runs of one schedule share a row.
function groupRuns(runs: PlannedRun[]): PlannedSchedule[] {
  const out = new Map<string, PlannedSchedule>()
  for (const run of runs) {
    const key = [run.kind, run.targets.join(','), run.label ?? ''].join('|')
    const seen = out.get(key)
    if (seen) seen.runs += 1
    else out.set(key, { key, first: run, runs: 1 })
  }
  return [...out.values()]
}

function KindGroups({
  heading,
  groups,
  quiet,
}: {
  heading: string
  groups: AlertKindGroup[]
  quiet: boolean
}) {
  const t = useUntypedNamespaceT('maintenance')
  if (groups.length === 0) return null
  return (
    <div className="space-y-1.5">
      <p className="text-xs font-medium text-muted-foreground">{heading}</p>
      <ul className="flex flex-wrap gap-1.5">
        {groups.map((g) => (
          <li key={g.group}>
            <Badge variant={quiet ? 'default' : 'outline'}>
              {t(`plan.group.${g.group}`, { defaultValue: g.group })}
            </Badge>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Shows what goes quiet, what still fires and what is scheduled inside a window. */
export function WindowPlan({
  plan,
  pending,
  failed,
  silence,
}: {
  plan: MaintenancePlan | undefined
  pending: boolean
  failed: boolean
  silence: boolean
}) {
  const { t, i18n } = useTranslation('maintenance')
  const ts = useUntypedNamespaceT('schedules')
  if (failed) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('plan.failed')}
      </p>
    )
  }
  if (pending) return <Skeleton className="h-24 w-full" />
  if (!plan) return null
  const fmt = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
  const schedules = groupRuns(plan.scheduled)
  const loud = [...plan.shared_firing, ...plan.still_firing].filter(
    (g, i, all) => all.findIndex((o) => o.group === g.group) === i,
  )
  return (
    <section
      aria-label={t('plan.title')}
      className="space-y-3 rounded-lg border p-3"
    >
      <h3 className="text-sm font-medium">{t('plan.title')}</h3>
      {silence ? (
        <>
          <KindGroups heading={t('plan.quiet')} groups={plan.quiet} quiet />
          <KindGroups
            heading={t('plan.stillFiring')}
            groups={loud}
            quiet={false}
          />
          {plan.shared_firing.length > 0 ? (
            <p className="text-xs text-muted-foreground">
              {t('plan.sharedHint')}
            </p>
          ) : null}
        </>
      ) : (
        <p className="text-sm text-muted-foreground">{t('plan.allFire')}</p>
      )}
      <div className="space-y-1">
        <p className="text-xs font-medium text-muted-foreground">
          {t('plan.apps', { total: plan.apps.length + plan.hidden_apps })}
        </p>
        {plan.apps.length > 0 ? (
          <TruncatedText text={plan.apps.join(', ')} className="text-sm" />
        ) : null}
        {plan.hidden_apps > 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('plan.hiddenApps', { total: plan.hidden_apps })}
          </p>
        ) : null}
      </div>
      <div className="space-y-1.5">
        <p className="text-xs font-medium text-muted-foreground">
          {t('plan.scheduled')}
        </p>
        {schedules.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('plan.nothingScheduled')}
          </p>
        ) : (
          <ul className="max-h-48 divide-y overflow-y-auto">
            {schedules.map(({ key, first, runs }) => (
              <li
                key={key}
                className="flex flex-wrap items-center justify-between gap-2 py-1.5 text-sm"
              >
                <div className="min-w-0">
                  <p className="break-words">
                    {ts(`kinds.${first.kind}`, { defaultValue: first.kind })}
                    {': '}
                    {[first.targets.join(', '), first.label]
                      .filter(Boolean)
                      .join(' ')}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {fmt.format(new Date(first.at))}
                    {runs > 1 ? ` ${t('plan.runs', { total: runs })}` : ''}
                  </p>
                </div>
                {first.command ? (
                  <CopyButton value={first.command} title={first.command}>
                    {t('plan.copyPause')}
                  </CopyButton>
                ) : null}
              </li>
            ))}
          </ul>
        )}
        {plan.truncated ? (
          <p className="text-xs text-muted-foreground">{t('plan.truncated')}</p>
        ) : null}
      </div>
    </section>
  )
}

// ref: da054830f886
