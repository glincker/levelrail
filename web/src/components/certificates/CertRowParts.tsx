import type { ReactNode } from 'react'
import { useState } from 'react'
import {
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  ClockGlassIcon,
  EllipsisGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { TONE_TEXT, type ExpiryTone } from './certHealth'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

const RING_ICON = {
  ok: CircleCheckGlassIcon,
  warn: TriangleAlertGlassIcon,
  danger: CircleXGlassIcon,
  muted: ClockGlassIcon,
} as const

// Display rule only: past about two years whole years read better than raw days.
const YEARS_AFTER_DAYS = 730

// Circumference of 100 so the dash length equals the share of validity left.
const RADIUS = 15.9155

/** Ring showing the share of the validity window left, with whole days inside. */
export function ExpiryRing({
  notBefore,
  notAfter,
  days,
  tone,
  label,
  date,
  className,
}: {
  notBefore?: string
  notAfter: string
  days: number
  tone: ExpiryTone
  label: string
  date?: string
  className?: string
}) {
  const { t } = useTranslation('https')
  const [now] = useState(() => Date.now())
  const Icon = RING_ICON[tone]
  const shown =
    days > YEARS_AFTER_DAYS
      ? t('certHub.yearsLeft', { count: Math.floor(days / 365) })
      : label
  const from = notBefore ? Date.parse(notBefore) : Number.NaN
  const to = Date.parse(notAfter)
  const span = to - from
  const share =
    Number.isNaN(from) || Number.isNaN(to) || span <= 0
      ? days > 0
        ? 100
        : 0
      : Math.round(Math.min(1, Math.max(0, (to - now) / span)) * 100)
  return (
    <span
      className={cn('inline-flex shrink-0 items-center gap-2', className)}
      title={date ? `${label} (${date})` : label}
    >
      <span className="relative inline-flex size-8 shrink-0 items-center justify-center">
        <svg
          viewBox="0 0 36 36"
          className={cn('size-full -rotate-90', TONE_TEXT[tone])}
          aria-hidden="true"
        >
          <circle
            cx="18"
            cy="18"
            r={RADIUS}
            fill="none"
            strokeWidth="3.5"
            className="stroke-muted"
          />
          <circle
            cx="18"
            cy="18"
            r={RADIUS}
            fill="none"
            strokeWidth="3.5"
            strokeLinecap="round"
            strokeDasharray={`${String(share)} 100`}
            className="stroke-current"
          />
        </svg>
        <Icon
          size="0.85em"
          aria-hidden="true"
          className={cn('absolute', TONE_TEXT[tone])}
        />
      </span>
      <span className="flex w-20 min-w-0 flex-col leading-tight sm:w-24">
        <TruncatedText
          as="span"
          text={shown}
          className={cn('truncate text-xs font-medium', TONE_TEXT[tone])}
        />
        {date ? (
          <TruncatedText
            as="span"
            text={date}
            className="truncate text-xs text-muted-foreground tabular-nums"
          />
        ) : null}
      </span>
    </span>
  )
}

/** The first covered names as small mono chips, the rest folded into +N. */
export function NameChips({
  names,
  max = 2,
  className,
}: {
  names: readonly string[]
  max?: number
  className?: string
}) {
  if (names.length === 0) return null
  const shown = names.slice(0, max)
  const rest = names.length - shown.length
  return (
    <span
      className={cn(
        'flex min-w-0 items-center gap-1 overflow-hidden',
        className,
      )}
      title={names.join(', ')}
    >
      {shown.map((n) => (
        <span
          key={n}
          className="min-w-0 max-w-44 truncate rounded bg-muted px-1.5 py-px font-mono text-xs text-muted-foreground"
        >
          <ClipReveal text={n} />
          {n}
        </span>
      ))}
      {rest > 0 ? (
        <span className="shrink-0 rounded border border-border px-1.5 py-px text-xs tabular-nums text-muted-foreground">
          +{rest}
        </span>
      ) : null}
    </span>
  )
}

/** Small pill for a count or state beside a row's name. */
export function RowChip({
  tone = 'muted',
  title,
  children,
}: {
  tone?: ExpiryTone
  title?: string
  children: ReactNode
}) {
  return (
    <span
      title={title}
      className={cn(
        'inline-flex h-5 shrink-0 items-center gap-1 rounded-full border border-border px-2 text-xs font-medium tabular-nums',
        TONE_TEXT[tone],
      )}
    >
      {children}
    </span>
  )
}

/** Overflow menu for the less common row actions. */
export function RowMenu({
  label,
  children,
}: {
  label: string
  children: ReactNode
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={label}
          />
        }
      >
        <EllipsisGlassIcon size="1.3em" aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">{children}</DropdownMenuContent>
    </DropdownMenu>
  )
}

/** A small certificate-and-seal drawing for empty lists, in theme colours. */
export function CertEmptyArt({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 96 72"
      aria-hidden="true"
      className={cn('h-16 w-auto text-muted-foreground', className)}
    >
      <rect
        x="10"
        y="8"
        width="62"
        height="46"
        rx="6"
        strokeWidth="1.5"
        className="fill-muted stroke-border"
      />
      <rect
        x="20"
        y="19"
        width="30"
        height="4"
        rx="2"
        className="fill-current opacity-40"
      />
      <rect
        x="20"
        y="28"
        width="40"
        height="3"
        rx="1.5"
        className="fill-current opacity-25"
      />
      <rect
        x="20"
        y="35"
        width="24"
        height="3"
        rx="1.5"
        className="fill-current opacity-25"
      />
      <circle
        cx="70"
        cy="50"
        r="13"
        strokeWidth="1.5"
        strokeDasharray="3 3"
        className="fill-card stroke-current"
      />
      <path
        d="M64 50l4 4 8-8"
        fill="none"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        className="stroke-tone-success"
      />
    </svg>
  )
}

/** Empty list state: the drawing, one line of copy and the primary action. */
export function CertEmpty({
  title,
  body,
  action,
}: {
  title: string
  body?: string
  action?: ReactNode
}) {
  return (
    <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed border-border px-4 py-8 text-center">
      <CertEmptyArt />
      <p className="text-sm font-medium text-foreground">{title}</p>
      {body ? (
        <p className="max-w-md text-xs text-muted-foreground">{body}</p>
      ) : null}
      {action ? <div className="pt-1">{action}</div> : null}
    </div>
  )
}

// ref: c0015cdec8af
