import { lazy, Suspense } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { StatusPill } from '@/components/kit/StatusPill'
import type { Tone } from '@/components/kit/tone'
import { LazyCleanUpDockerDialog } from '../LazyCleanUpDockerDialog'
import type { AttentionItem } from '../../lib/attention'
import { attentionHref, type AttentionLevel } from '../../lib/attentionSummary'
import { unsnoozeNow } from './snoozeStore'
import { useAttentionSummary } from './useAttentionSummary'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Only needed once the popover shows an issue.
const SilenceMenu = lazy(() =>
  import('../attention/SilenceMenu').then((m) => ({ default: m.SilenceMenu })),
)

const LEVEL_TONE: Record<AttentionLevel, Tone> = {
  ok: 'success',
  warning: 'warning',
  critical: 'danger',
}

function IssueRow({ issue }: { issue: AttentionItem }) {
  const navigate = useNavigate()
  const { t } = useTranslation()
  const critical = issue.severity === 'critical'
  const Icon = critical ? CircleAlertGlassIcon : TriangleAlertGlassIcon
  return (
    <li className="flex items-start gap-2.5 rounded-lg px-2 py-2">
      <Icon
        aria-hidden="true"
        className={`mt-0.5 size-5 shrink-0 ${
          critical ? 'text-destructive' : 'text-tone-warning'
        }`}
      />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">
          <ClipReveal text={issue.title} />
          {issue.title}
        </p>
        <p className="line-clamp-3 text-xs break-words text-muted-foreground">
          <ClipReveal text={issue.detail} />
          {issue.detail}
        </p>
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
          {issue.id === 'disk' ? (
            <LazyCleanUpDockerDialog key="cleanup" />
          ) : (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void navigate({ to: attentionHref(issue.target) })}
            >
              {t('shell.status.view')}
            </Button>
          )}
          <Suspense fallback={null}>
            <SilenceMenu
              issueKey={issue.id}
              severity={issue.severity}
              title={issue.title}
            />
          </Suspense>
        </div>
      </div>
    </li>
  )
}

export function StatusChip() {
  const { t } = useTranslation()
  const { level, count, visible, snoozed } = useAttentionSummary()
  const navigate = useNavigate()
  const label =
    level === 'ok' ? t('shell.status.ok') : t('shell.status.issues', { count })

  return (
    <Popover>
      <PopoverTrigger
        render={
          <button
            type="button"
            aria-label={t('shell.status.triggerLabel', { label })}
            className="inline-flex items-center rounded-full outline-hidden focus-visible:ring-2 focus-visible:ring-ring @max-md:min-h-10 max-sm:min-h-10"
          />
        }
      >
        <StatusPill
          tone={LEVEL_TONE[level]}
          label={label}
          live={level === 'critical'}
          size="md"
        />
      </PopoverTrigger>
      <PopoverContent
        align="end"
        className="w-96 max-w-[calc(100vw-1rem)]"
        glass
      >
        <PopoverHeader>
          <PopoverTitle>{t('shell.status.title')}</PopoverTitle>
        </PopoverHeader>
        {visible.length === 0 ? (
          <div className="flex flex-col items-center gap-1.5 px-2 py-6 text-center">
            <CircleCheckGlassIcon
              aria-hidden="true"
              className="size-8 text-tone-success"
            />
            <p className="text-sm text-muted-foreground">
              {t('shell.status.healthy')}
            </p>
          </div>
        ) : (
          <ul className="flex flex-col">
            {visible.map((i) => (
              <IssueRow key={i.id} issue={i} />
            ))}
          </ul>
        )}
        {snoozed.length > 0 ? (
          <div className="mt-1 flex items-center justify-between border-t border-border px-2 pt-2 text-xs text-muted-foreground">
            <span>
              {t('shell.status.snoozedCount', { count: snoozed.length })}
            </span>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => {
                snoozed.forEach((i) => {
                  unsnoozeNow(i.id)
                })
                void navigate({ to: '/status' })
              }}
            >
              {t('shell.status.showAgain')}
            </Button>
          </div>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}
