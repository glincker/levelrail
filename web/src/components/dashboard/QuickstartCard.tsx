import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { ApiError } from '../../lib/apiError'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useMeQuickstart,
  useQuickstartAction,
  type MeQuickstart,
  type QuickstartStepId,
} from '../../queries/meQuickstart'

// The API still names the old Git settings path, which no longer has a page.
const HREF_ALIASES: Record<string, string> = {
  '/settings/git': '/settings/git-connections',
}

// Connecting a source or a hub is a root-only route.
const ROOT_STEPS: ReadonlySet<QuickstartStepId> = new Set([
  'connect_source',
  'connect_hub',
])

export function QuickstartCardView({
  data,
  onAction,
  plain = false,
  pending = false,
  isRoot,
}: {
  data: MeQuickstart
  isRoot: boolean
  pending?: boolean
  /** Drops the card surface when a popover already provides one. */
  plain?: boolean
  onAction: (
    action: 'skip' | 'unskip' | 'dismiss',
    step?: QuickstartStepId,
  ) => void
}) {
  const { t } = useTranslation('getStarted')
  const open = data.steps.filter((s) => !s.skipped)
  const skipped = data.steps.filter((s) => s.skipped)
  return (
    <section
      id="quickstart"
      aria-label={t('quickstart.title')}
      className={cn(
        'scroll-mt-20 space-y-2',
        plain ? 'p-1' : [CARD_SURFACE, 'p-3'],
      )}
    >
      <div className="flex items-center gap-2">
        <h2 className="min-w-0 flex-1 text-sm font-semibold text-foreground">
          {t('quickstart.title')}
        </h2>
        <span className="text-xs text-muted-foreground tabular-nums">
          {t('quickstart.progress', { done: data.done, total: data.total })}
        </span>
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
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={pending}
                  onClick={() => {
                    onAction('skip', s.id)
                  }}
                >
                  {t('quickstart.skip')}
                </Button>
                {!isRoot && ROOT_STEPS.has(s.id) ? (
                  <span className="text-xs text-muted-foreground">
                    {t('meta.adminStep')}
                  </span>
                ) : s.href ? (
                  <Link
                    to={HREF_ALIASES[s.href] ?? s.href}
                    className={cn(buttonVariants({ size: 'sm' }), 'shrink-0')}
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
        <div className="space-y-1 text-xs text-muted-foreground">
          <p>{t('quickstart.skippedCount', { count: skipped.length })}</p>
          <ul className="space-y-1">
            {skipped.map((s) => (
              <li key={s.id} className="flex items-center gap-2">
                <span className="min-w-0 flex-1">
                  {t(`quickstart.steps.${s.id}`)}
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={pending}
                  onClick={() => {
                    onAction('unskip', s.id)
                  }}
                >
                  {t('quickstart.unskip')}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={pending}
        onClick={() => {
          onAction('dismiss')
        }}
      >
        {t('quickstart.dismiss')}
      </Button>
    </section>
  )
}

/** QuickstartCard is the per-user first-deploy checklist; it hides on dismissal, errors and 403. */
export function QuickstartCard({ plain }: { plain?: boolean }) {
  const { data, error } = useMeQuickstart()
  const act = useQuickstartAction()
  const isRoot = useIsRoot()
  if (!data || data.dismissed) return null
  if (error instanceof ApiError && error.status === 403) return null
  return (
    <QuickstartCardView
      data={data}
      isRoot={isRoot}
      plain={plain}
      pending={act.isPending}
      onAction={(action, step) => {
        act.mutate({ action, step })
      }}
    />
  )
}

export default QuickstartCard

// ref: b87415908520
