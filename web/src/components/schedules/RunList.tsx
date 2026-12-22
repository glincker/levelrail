import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import type { ScheduleEntry } from '@/queries/schedules'
import { clockLabel, type DayRun } from './runs'
import { KIND_ICON } from './kinds'

export function RunList({ runs }: { runs: DayRun[] }) {
  const { t } = useTranslation('schedules')
  const name = (e: ScheduleEntry) =>
    [t(`kinds.${e.kind}`), e.targets.join(', ')].filter(Boolean).join(' ')

  return (
    <ul className="divide-y rounded-lg border">
      {runs.map(({ run, from }) => {
        const e = run.entry
        const Icon = KIND_ICON[e.kind]
        return (
          <li key={run.id} className="px-3 py-2 text-sm">
            <div className="flex items-center gap-2 sm:gap-3">
              <time dateTime={e.at} className="w-12 shrink-0 tabular-nums">
                {clockLabel(from)}
              </time>
              <Icon className="size-4 shrink-0" aria-hidden="true" />
              <span className="shrink-0 font-medium">
                {t(`kinds.${e.kind}`)}
              </span>
              <TruncatedText
                as="span"
                text={e.targets.join(', ')}
                className="min-w-0 truncate"
              />
              <TruncatedText
                as="span"
                text={e.label ?? ''}
                className="ml-auto truncate text-muted-foreground"
              />
            </div>
            {run.clashes.length > 0 ? (
              <p className="flex items-start gap-1.5 pt-1 text-xs text-warning">
                <TriangleAlertGlassIcon
                  className="size-4 shrink-0"
                  aria-hidden="true"
                />
                {t('clashesWith', {
                  others: [...new Set(run.clashes.map(name))].join('; '),
                })}
              </p>
            ) : null}
          </li>
        )
      })}
    </ul>
  )
}

// ref: 2b1554aab267
