import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import {
  CommitGraphGlassIcon,
  GitBranchGlassIcon,
  RefreshCwGlassIcon,
  UndoGlassIcon,
} from '@thesvg/ui-react'
import { RelativeTime, StatusPill } from '@/components/kit'
import { DurationBar } from '@/components/kit/DurationBar'
import { cn } from '@/lib/utils'
import type { Deployment } from '../../types/deployment'
import {
  durationLabel,
  durationMs,
  headline,
  initials,
  isProduction,
  isRollback,
  rowKind,
  shortSha,
  statusView,
  stepProgress,
  subtitle,
} from '../../lib/deploymentPresentation'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import { ClipReveal } from '@/components/ui/ClipReveal'

export function StatusCell({
  d,
  now,
  maxMs = 0,
}: {
  d: Deployment
  now: number
  maxMs?: number
}) {
  const v = statusView(d.status)
  const Icon = v.icon
  const dur = durationLabel(d, now)
  const steps = d.status === 'building' ? stepProgress(d) : ''
  return (
    <span className="flex shrink-0 items-center gap-2">
      <StatusPill
        size="sm"
        tone={v.tone}
        label={v.label}
        icon={
          <SpinIcon
            icon={Icon}
            className={cn('size-4.5', v.spin && 'lr-spin')}
            aria-hidden="true"
          />
        }
      />
      {dur && (
        <span className="flex flex-col gap-1 font-mono text-xs text-muted-foreground tabular-nums">
          {dur}
          <DurationBar value={durationMs(d, now) ?? 0} max={maxMs} />
        </span>
      )}
      {steps && <span className="text-xs text-muted-foreground">{steps}</span>}
    </span>
  )
}

export function EnvPill({ d }: { d: Deployment }) {
  const { t: tp } = useTranslation('panelCopy')
  if (!d.environment) return null
  const current = d.is_live && isProduction(d.environment)
  return (
    <span
      title={current ? tp('more.currentProduction') : d.environment}
      className={cn(
        'inline-flex h-5 shrink-0 items-center rounded-full border px-2 text-xs font-medium capitalize',
        current
          ? 'border-tone-accent-border bg-tone-accent-soft text-tone-accent'
          : 'border-border text-muted-foreground',
      )}
    >
      {d.environment}
      {current && <span className="sr-only"> {tp('more.currentRelease')}</span>}
    </span>
  )
}

export function Author({ name }: { name: string }) {
  if (!name) return null
  return (
    <span
      title={name}
      className="flex size-5 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-medium text-muted-foreground"
    >
      <span aria-hidden="true">{initials(name)}</span>
      <span className="sr-only">{name}</span>
    </span>
  )
}

export function RowThumb({ url, app }: { url: string | null; app: string }) {
  const [failed, setFailed] = useState<string | null>(null)
  if (url === null || url === failed) return null
  return (
    <img
      src={url}
      alt={`Preview of the ${app} deployment`}
      loading="lazy"
      decoding="async"
      onError={() => {
        setFailed(url)
      }}
      className="h-6 w-10 shrink-0 rounded-sm border border-border object-cover object-top"
    />
  )
}

export interface DeploymentRowProps {
  d: Deployment
  now: number
  open: boolean
  focused: boolean
  onOpen: (id: string) => void
}

export function DeploymentRow({
  d,
  now,
  open,
  focused,
  onOpen,
}: DeploymentRowProps) {
  const kind = rowKind(d)
  const sub = subtitle(d)
  const rollback = isRollback(d)
  const muted = kind === 'superseded' || d.status === 'canceled'
  const Lead = rollback ? UndoGlassIcon : null
  return (
    <button
      type="button"
      data-deployment-id={d.id}
      data-kind={kind}
      aria-current={open ? 'true' : undefined}
      onClick={() => {
        onOpen(d.id)
      }}
      className={cn(
        'flex w-full cursor-pointer flex-col gap-1 px-3 py-2.5 text-left outline-none transition-colors hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:ring-inset xl:flex-row xl:items-center xl:gap-3',
        open && 'bg-state-selected',
        focused && 'ring-2 ring-ring/60 ring-inset',
        muted && 'opacity-70',
      )}
    >
      <span className="flex min-w-0 items-center gap-2 xl:contents">
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="flex min-w-0 items-center gap-1.5 text-sm font-medium">
            {Lead ? (
              <Lead
                className="size-3.5 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
            ) : kind === 'redeploy' ? (
              <RefreshCwGlassIcon
                className="size-5 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
            ) : null}
            <span className="truncate">
              <ClipReveal text={headline(d)} />
              {headline(d)}
            </span>
          </span>
          {sub && (
            <span
              className={cn(
                'truncate text-xs',
                d.status === 'failed'
                  ? 'text-tone-danger'
                  : 'text-muted-foreground',
              )}
            >
              <ClipReveal text={sub} />
              {sub}
            </span>
          )}
          {d.note && (
            <span className="truncate text-xs text-tone-info">
              <ClipReveal text={d.note} />
              {d.note}
            </span>
          )}
        </span>
        <StatusCell d={d} now={now} />
      </span>
      <span className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground xl:contents">
        <span className="xl:w-24">
          <EnvPill d={d} />
        </span>
        <span className="max-w-40 truncate font-medium text-foreground xl:w-32">
          <ClipReveal text={d.app} />
          {d.app}
        </span>
        <span className="flex items-center gap-1 font-mono xl:w-20">
          {!rollback && d.commit_sha && (
            <>
              <CommitGraphGlassIcon className="size-5" aria-hidden="true" />
              {shortSha(d.commit_sha)}
            </>
          )}
        </span>
        <span className="flex max-w-32 items-center gap-1 overflow-hidden font-mono xl:w-28">
          {!rollback && d.branch && (
            <>
              <GitBranchGlassIcon
                className="size-5 shrink-0"
                aria-hidden="true"
              />
              <span className="truncate">
                <ClipReveal text={d.branch} />
                {d.branch}
              </span>
            </>
          )}
        </span>
        <span className="xl:w-20 xl:text-right">
          <RelativeTime at={d.started_at} live />
        </span>
        <RowThumb url={d.preview_image_url} app={d.app} />
        <Author name={d.author} />
      </span>
    </button>
  )
}
