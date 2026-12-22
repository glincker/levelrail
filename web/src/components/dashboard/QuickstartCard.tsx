import { useEffect, useRef } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { CARD_SURFACE } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { ApiError } from '../../lib/apiError'
import {
  useMeQuickstart,
  useQuickstartAction,
  type MeQuickstart,
  type QuickstartStepId,
} from '../../queries/meQuickstart'
import { Summary } from '@/components/ui/summary'
import { TruncatedText } from '@/components/ui/TruncatedText'

const ghost =
  'rounded px-1.5 py-0.5 text-xs text-muted-foreground hover:text-foreground pointer-coarse:min-h-10'

// The API still names the old Git settings path, which no longer has a page.
const HREF_ALIASES: Record<string, string> = {
  '/settings/git': '/settings/git-connections',
}

export function QuickstartCardView({
  data,
  onAction,
}: {
  data: MeQuickstart
  onAction: (
    action: 'skip' | 'unskip' | 'dismiss',
    step?: QuickstartStepId,
  ) => void
}) {
  const { t } = useTranslation('getStarted')
  const open = data.steps.filter((s) => !s.skipped)
  const skipped = data.steps.filter((s) => s.skipped)
  const finished = open.length > 0 && open.every((s) => s.done)
  const dismissRef = useRef<HTMLButtonElement>(null)
  const wasFinished = useRef(finished)
  useEffect(() => {
    // The full card unmounts when the last step completes; keep focus on a live control.
    if (finished && !wasFinished.current) dismissRef.current?.focus()
    wasFinished.current = finished
  }, [finished])
  if (finished) {
    // Finished: one slim line, driven by state so nothing toggles or shifts.
    return (
      <section
        id="quickstart"
        aria-label={t('quickstart.title')}
        className={cn(
          CARD_SURFACE,
          'flex scroll-mt-20 items-center gap-2 px-3 py-2',
        )}
      >
        <CircleCheckGlassIcon
          aria-hidden
          className="size-5 shrink-0 text-tone-success"
        />
        <TruncatedText
          as="h2"
          text={t('quickstart.title')}
          className="min-w-0 flex-1 truncate text-sm font-semibold text-foreground"
        />
        <span className="text-xs text-muted-foreground tabular-nums">
          {t('quickstart.progress', { done: data.done, total: data.total })}
        </span>
        <button
          ref={dismissRef}
          type="button"
          aria-label={t('quickstart.dismiss')}
          onClick={() => {
            onAction('dismiss')
          }}
          className="rounded-full p-1 text-muted-foreground hover:bg-muted hover:text-foreground max-sm:-m-1.5 max-sm:flex max-sm:size-8 max-sm:items-center max-sm:justify-center"
        >
          <XGlassIcon aria-hidden className="size-4.5" />
        </button>
      </section>
    )
  }
  return (
    <section
      id="quickstart"
      aria-label={t('quickstart.title')}
      className={cn(CARD_SURFACE, 'scroll-mt-20 space-y-2 p-3')}
    >
      <div className="flex items-center gap-2">
        <h2 className="min-w-0 flex-1 text-sm font-semibold text-foreground">
          {t('quickstart.title')}
        </h2>
        <span className="text-xs text-muted-foreground tabular-nums">
          {t('quickstart.progress', { done: data.done, total: data.total })}
        </span>
        <button
          type="button"
          aria-label={t('quickstart.dismiss')}
          onClick={() => {
            onAction('dismiss')
          }}
          className="rounded-full p-1 text-muted-foreground hover:bg-muted hover:text-foreground max-sm:-m-1.5 max-sm:flex max-sm:size-8 max-sm:items-center max-sm:justify-center"
        >
          <XGlassIcon aria-hidden className="size-4.5" />
        </button>
      </div>
      <progress
        aria-label={t('quickstart.title')}
        max={Math.max(data.total, 1)}
        value={data.done}
        className="h-0.5 w-full overflow-hidden rounded-full bg-muted [&::-moz-progress-bar]:bg-primary [&::-webkit-progress-bar]:bg-muted [&::-webkit-progress-value]:bg-primary"
      />
      <ul className="divide-y divide-border">
        {open.map((s) => (
          <li
            key={s.id}
            data-step={s.id}
            className="flex items-center gap-2 py-1.5 first:pt-0 last:pb-0"
          >
            {s.done ? (
              <CircleCheckGlassIcon
                aria-hidden
                className="size-5 shrink-0 text-tone-success"
              />
            ) : (
              <CircleDashedGlassIcon
                aria-hidden
                className="size-5 shrink-0 text-muted-foreground"
              />
            )}
            <span
              className={`min-w-0 flex-1 text-sm ${s.done ? 'text-muted-foreground line-through' : 'text-foreground'}`}
            >
              {t(`quickstart.steps.${s.id}`)}
              {s.optional ? (
                <span className="text-xs text-muted-foreground">
                  {' '}
                  ({t('quickstart.optional')})
                </span>
              ) : null}
            </span>
            {s.done ? null : (
              <>
                <button
                  type="button"
                  className={ghost}
                  onClick={() => {
                    onAction('skip', s.id)
                  }}
                >
                  {t('quickstart.skip')}
                </button>
                {s.href ? (
                  <Link
                    to={HREF_ALIASES[s.href] ?? s.href}
                    className="inline-flex shrink-0 items-center gap-1 text-xs font-medium text-foreground underline-offset-2 hover:underline pointer-coarse:min-h-10"
                  >
                    {t(`quickstart.cta.${s.id}`)}
                    <ArrowRightGlassIcon aria-hidden className="size-4" />
                  </Link>
                ) : null}
              </>
            )}
          </li>
        ))}
      </ul>
      {skipped.length > 0 ? (
        <details className="text-xs text-muted-foreground">
          <Summary className="hover:text-foreground">
            {t('quickstart.skippedCount', { count: skipped.length })}
          </Summary>
          <ul className="mt-1 space-y-1">
            {skipped.map((s) => (
              <li key={s.id} className="flex items-center gap-2">
                <span className="min-w-0 flex-1">
                  {t(`quickstart.steps.${s.id}`)}
                </span>
                <button
                  type="button"
                  className={ghost}
                  onClick={() => {
                    onAction('unskip', s.id)
                  }}
                >
                  {t('quickstart.unskip')}
                </button>
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </section>
  )
}

/** QuickstartCard is the per-user first-deploy checklist; it hides on dismissal, errors and 403. */
export function QuickstartCard() {
  const { data, error } = useMeQuickstart()
  const act = useQuickstartAction()
  if (!data || data.dismissed) return null
  if (error instanceof ApiError && error.status === 403) return null
  return (
    <QuickstartCardView
      data={data}
      onAction={(action, step) => {
        act.mutate({ action, step })
      }}
    />
  )
}

export default QuickstartCard

// ref: b87415908520
