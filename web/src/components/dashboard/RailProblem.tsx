import { Suspense, lazy } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  ChevronDownGlassIcon,
  CircleCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import type { AppsSummary } from '../../queries/appPages'
import { FIX_TONE } from './fixTone'
import { RecoveryChip } from './RecoveryChip'
import { RECOVERY_ID, useRailProblems } from './useRailProblems'
import { useSuggestionRunner } from './useSuggestionRunner'

const ProblemList = lazy(() => import('./ProblemList'))

/** The worst problem as one sentence with one fix; causes, logs and the others wait behind a count. */
export function RailProblem({
  summary,
  quiet = false,
  counted = false,
}: {
  summary?: AppsSummary
  /** The header is hidden: speak only when something is wrong. */
  quiet?: boolean
  /** Healthy counts are already shown, so a calm line would repeat them. */
  counted?: boolean
}) {
  const { t } = useTranslation('dashboard')
  const { problems, snoozed, isLoading, incomplete } = useRailProblems()
  const run = useSuggestionRunner()
  const worst = problems[0]
  const others = problems.length - 1
  if (quiet && !worst) return null
  if (isLoading || (!worst && !summary))
    return <div className="h-8" aria-hidden="true" />
  if (counted && !worst && !incomplete && snoozed.length === 0) return null

  const Icon = incomplete ? TriangleAlertGlassIcon : CircleCheckGlassIcon
  const calm = incomplete
    ? t('strip.unchecked')
    : summary && summary.running === summary.total
      ? t('rail.allRunning', { count: summary.total })
      : t('greeting.running', {
          running: summary?.running,
          count: summary?.total,
        })
  const more =
    others > 0
      ? `+${String(others)}`
      : worst
        ? t('strip.details')
        : t('strip.showSnoozed', { count: snoozed.length })
  const moreLabel =
    others > 0 ? t('greeting.more', { count: others }) : undefined
  return (
    <div className="flex min-h-8 flex-wrap items-center gap-x-2.5 gap-y-1.5">
      <p
        role="status"
        className="flex min-w-0 items-center gap-1.5 text-sm font-medium wrap-anywhere text-foreground"
      >
        {worst ? (
          <>
            {/* A signal light: the one saturated mark in the header. */}
            <span
              aria-hidden="true"
              className={cn(
                'mx-1.5 size-2.5 shrink-0 rounded-full ring-4',
                worst.tone === 'danger'
                  ? 'bg-tone-danger-solid ring-tone-danger-soft'
                  : 'bg-tone-warning-solid ring-tone-warning-soft',
              )}
            />
            {t(`problems.headline.${worst.headline.key}`, {
              name: worst.headline.name,
              count: worst.headline.count,
              port: worst.headline.port,
            })}
          </>
        ) : (
          <>
            <Icon
              aria-hidden="true"
              className={cn(
                'size-5 shrink-0',
                incomplete ? 'text-tone-warning' : 'text-tone-success',
              )}
            />
            {calm}
          </>
        )}
      </p>
      <span className="flex items-center gap-1 empty:hidden">
        {worst?.id === RECOVERY_ID ? (
          <RecoveryChip />
        ) : worst ? (
          <Button
            size="sm"
            variant="outline"
            className={FIX_TONE[worst.tone]}
            onClick={() => {
              run(worst.action.spec)
            }}
          >
            {worst.action.label ?? t(`problems.action.${worst.action.key}`)}
            <ArrowRightGlassIcon aria-hidden="true" size="1.3em" />
          </Button>
        ) : null}
        {worst || snoozed.length > 0 ? (
          <Popover>
            <PopoverTrigger
              aria-label={moreLabel}
              title={moreLabel}
              render={<Button size="sm" variant="ghost" className="px-2" />}
            >
              {more}
              <ChevronDownGlassIcon aria-hidden="true" size="1.3em" />
            </PopoverTrigger>
            <PopoverContent
              align="start"
              className="max-h-(--available-height) w-[min(34rem,92vw)] overflow-y-auto"
            >
              <PopoverTitle className="px-1">{t('rail.problems')}</PopoverTitle>
              <Suspense fallback={<Skeleton className="h-24 w-full" />}>
                <ProblemList problems={problems} snoozed={snoozed} />
              </Suspense>
            </PopoverContent>
          </Popover>
        ) : null}
      </span>
    </div>
  )
}

// ref: e3dee3f4fbae
