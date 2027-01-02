import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { AttentionItem } from '../../lib/attention'
import type { Problem } from '../../lib/dashboardProblems'
import { appSampleQueryOptions } from '../../queries/appPages'
import { unsnoozeNow } from '../shell/snoozeStore'
import { ProblemRow } from './ProblemRow'
import { FixSafeProblems } from './FixSafeProblems'
import { RecoveryChip } from './RecoveryChip'
import { RECOVERY_ID } from './useRailProblems'
import { useSuggestionRunner } from './useSuggestionRunner'

/** Every open problem with its cause, fix, logs and raw output, for the header popover. */
export default function ProblemList({
  problems,
  snoozed,
}: {
  problems: Problem[]
  snoozed: AttentionItem[]
}) {
  const { t } = useTranslation('dashboard')
  const run = useSuggestionRunner()
  const apps = useQuery(appSampleQueryOptions()).data
  return (
    <>
      <ul className="space-y-1">
        {problems.map((p, i) =>
          p.id === RECOVERY_ID ? (
            <li key={p.id} className="flex items-center gap-3 px-3 py-1">
              <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted">
                <TriangleAlertGlassIcon
                  aria-hidden="true"
                  className="size-5 text-tone-warning"
                />
              </span>
              <span className="min-w-0 flex-1 text-sm font-medium">
                {p.name}
              </span>
              <RecoveryChip />
            </li>
          ) : (
            <ProblemRow
              key={p.id}
              problem={p}
              focused={i === 0}
              app={
                p.resource === 'app'
                  ? apps?.find((a) => a.name === p.name)
                  : undefined
              }
              onRun={run}
            />
          ),
        )}
      </ul>
      <div className="flex flex-wrap items-center gap-1 border-t border-border pt-2">
        <FixSafeProblems problems={problems} />
        <Button
          size="sm"
          variant="ghost"
          nativeButton={false}
          render={<Link to="/status" />}
        >
          {t('nextSteps.seeAll')}
        </Button>
        {snoozed.length > 0 ? (
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              snoozed.forEach((i) => {
                unsnoozeNow(i.id)
              })
            }}
          >
            {t('strip.showSnoozed', { count: snoozed.length })}
          </Button>
        ) : null}
      </div>
    </>
  )
}

// ref: d1351d726ed8
