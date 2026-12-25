import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Badge } from '@/components/ui/badge'
import { InfoTip } from '@/components/ui/info-tip'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { cn } from '@/lib/utils'

const METER_FILL: Record<GlassTileTone, string> = {
  muted: 'bg-tone-neutral-solid',
  accent: 'bg-tone-accent-solid',
  success: 'bg-tone-success-solid',
  warning: 'bg-tone-warning-solid',
  danger: 'bg-tone-danger-solid',
}

/** Segments out of a total. Without a label it is decoration next to text that says the same. */
export function SegmentMeter({
  value,
  total,
  tone,
  label,
  className,
}: {
  value: number
  total: number
  tone: GlassTileTone
  label?: string
  className?: string
}) {
  return (
    <div
      {...(label
        ? {
            role: 'meter',
            'aria-label': label,
            'aria-valuemin': 0,
            'aria-valuemax': total,
            'aria-valuenow': value,
          }
        : { 'aria-hidden': true })}
      className={cn('flex gap-1', className)}
    >
      {Array.from({ length: total }, (_, i) => (
        <span
          key={i}
          className={cn(
            'h-full flex-1 rounded-full transition-colors motion-reduce:transition-none',
            i < value ? METER_FILL[tone] : 'bg-foreground/10',
          )}
        />
      ))}
    </div>
  )
}

/** One sign-in method: what it is, its state at a glance and one action. */
export function SecurityRow({
  id,
  icon,
  title,
  info,
  on,
  badge,
  hint,
  actions,
  children,
}: {
  id?: string
  icon: ReactNode
  title: string
  info?: ReactNode
  /** Tints the tile and invites the action while off. Leave out until it is known. */
  on?: boolean
  badge?: string
  hint?: ReactNode
  actions?: ReactNode
  children?: ReactNode
}) {
  return (
    <div id={id} className="scroll-mt-24 space-y-3">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <GlassTile
          tone={on === undefined ? 'accent' : on ? 'success' : 'muted'}
        >
          {icon}
        </GlassTile>
        <div className="min-w-0 flex-1 basis-40">
          <div className="flex flex-wrap items-center gap-x-2">
            <h3 className="text-sm font-medium">{title}</h3>
            {info ? <InfoTip label={title}>{info}</InfoTip> : null}
            {badge ? (
              <Badge variant={on ? 'success' : 'muted'}>{badge}</Badge>
            ) : null}
          </div>
          {hint ? (
            <div className="text-xs break-words text-muted-foreground">
              {hint}
            </div>
          ) : null}
        </div>
        <div
          data-slot="security-actions"
          className="ml-auto flex flex-wrap items-center justify-end gap-2"
        >
          {actions}
        </div>
      </div>
      {children}
    </div>
  )
}

/** A short setting for the narrow rail: tile, name with one quiet line, control, all on one row. */
export function RailRow({
  icon,
  title,
  info,
  hint,
  control,
  children,
}: {
  icon: ReactNode
  title: ReactNode
  info?: ReactNode
  hint?: ReactNode
  control?: ReactNode
  children?: ReactNode
}) {
  return (
    <div className="space-y-2 py-1.5">
      <div className="flex items-center gap-3">
        {icon}
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5 text-sm font-medium">
            {title}
            {info}
          </div>
          {hint ? (
            <div className="text-xs wrap-anywhere text-muted-foreground">
              {hint}
            </div>
          ) : null}
        </div>
        {control ? <div className="shrink-0">{control}</div> : null}
      </div>
      {children}
    </div>
  )
}

export function CardLoading({ rows = 2 }: { rows?: number }) {
  const { t } = useTranslation('settings')
  return (
    <div
      className="space-y-2"
      role="status"
      aria-label={t('accountPage.loading')}
    >
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="h-10 w-full" />
      ))}
    </div>
  )
}

export function CardError({
  onRetry,
  retrying = false,
}: {
  onRetry: () => void
  retrying?: boolean
}) {
  const { t } = useTranslation('settings')
  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon
        className="text-tone-warning"
        size="1.7em"
        aria-hidden="true"
      />
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>{t('accountPage.loadError')}</span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={retrying}
          onClick={onRetry}
        >
          {t('accountPage.retry')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}
