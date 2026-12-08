import { useTranslation } from 'react-i18next'
import { BanGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  useAppSleepActions,
  type AppSleep,
  type SleepIssue,
} from '../../queries/appSleep'
import { FixButton } from '../settingsKit/FixButton'

/** SleepIssues lists what blocks or risks sleep, each with the server's own fix. */
export function SleepIssues({
  appName,
  sleep,
}: Readonly<{ appName: string; sleep: AppSleep }>) {
  const { t } = useTranslation('deploys')
  const { applyFix } = useAppSleepActions(appName)
  const rows: { issue: SleepIssue; blocker: boolean }[] = [
    ...sleep.blockers.map((issue) => ({ issue, blocker: true })),
    ...sleep.warnings.map((issue) => ({ issue, blocker: false })),
  ]
  if (rows.length === 0) return null
  return (
    <ul
      aria-label={t('appSleep.checklistLabel')}
      className="divide-y divide-border rounded-xl border border-border bg-card px-4"
    >
      {rows.map(({ issue, blocker }) => {
        const Icon = blocker ? BanGlassIcon : TriangleAlertGlassIcon
        const { fix } = issue
        return (
          <li
            key={issue.code}
            className="flex flex-wrap items-start gap-3 py-2"
          >
            <Icon
              aria-hidden="true"
              className={`mt-0.5 size-5 shrink-0 ${blocker ? 'text-tone-danger' : 'text-tone-warning'}`}
            />
            <div className="min-w-0 flex-1 basis-56">
              <p className="text-sm font-medium text-foreground">
                <span className="sr-only">
                  {t(
                    blocker ? 'appSleep.blockedPrefix' : 'appSleep.warnPrefix',
                  )}
                </span>
                {issue.title}
              </p>
              <p className="text-xs text-muted-foreground">{issue.detail}</p>
            </div>
            {fix ? (
              <FixButton
                label={fix.label}
                effect={issue.detail || issue.title}
                active
                primary={blocker}
                onFix={() => applyFix.mutateAsync(fix)}
              />
            ) : null}
          </li>
        )
      })}
    </ul>
  )
}

// ref: 14a75fe5232f
