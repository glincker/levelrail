import { useId, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type TelemetryState = 'ok' | 'warn' | 'fault'

const LED: Record<TelemetryState, string> = {
  ok: 'bg-tone-success-solid shadow-[0_0_6px_1px_var(--tone-success-solid)]',
  warn: 'bg-tone-warning-solid shadow-[0_0_6px_1px_var(--tone-warning-solid)]',
  fault: 'bg-tone-danger-solid shadow-[0_0_6px_1px_var(--tone-danger-solid)]',
}

const SEGMENT_ON: Record<TelemetryState, string> = {
  ok: 'bg-tone-success-solid',
  warn: 'bg-tone-warning-solid',
  fault: 'bg-tone-danger-solid',
}

const STATE_TEXT: Record<TelemetryState, string> = {
  ok: 'text-tone-success',
  warn: 'text-tone-warning',
  fault: 'text-tone-danger',
}

/** TelemetryPanel is a compact HUD column of labelled readouts, stacking under content on narrow widths. */
export function TelemetryPanel({
  label,
  className,
  children,
}: {
  label: string
  className?: string
  children: ReactNode
}) {
  return (
    <div
      role="group"
      aria-label={label}
      data-slot="telemetry-panel"
      className={cn(
        'relative isolate flex min-w-0 flex-col gap-3 overflow-clip rounded-(--glinr-radius-card) bg-card/60 p-3 font-mono ring-1 ring-foreground/10',
        className,
      )}
    >
      <span
        aria-hidden="true"
        className="telemetry-backdrop pointer-events-none absolute -inset-y-32 inset-x-0 -z-10"
      />
      {children}
    </div>
  )
}

/** TelemetrySection is a small-caps mono label over a hairline-divided list of readouts. */
export function TelemetrySection({
  title,
  children,
}: {
  title: ReactNode
  children: ReactNode
}) {
  const id = useId()
  return (
    <section
      aria-labelledby={id}
      className="relative rounded-md bg-card px-2.5 py-2"
    >
      <h2
        id={id}
        className="flex items-center gap-2 pb-1 text-xs leading-4 font-medium text-muted-foreground"
      >
        {title}
        <span aria-hidden="true" className="h-px w-6 bg-border" />
      </h2>
      <dl className="divide-y divide-border/30 [&>div:nth-child(2)]:motion-safe:[animation-delay:60ms] [&>div:nth-child(3)]:motion-safe:[animation-delay:120ms] [&>div:nth-child(4)]:motion-safe:[animation-delay:180ms]">
        {children}
      </dl>
    </section>
  )
}

/** TelemetryLed is a decorative status dot; the state must also be present as text beside it. */
export function TelemetryLed({
  state,
  className,
}: {
  state: TelemetryState
  className?: string
}) {
  return (
    <span
      aria-hidden="true"
      data-state={state}
      className={cn(
        'inline-block size-2 shrink-0 rounded-full',
        LED[state],
        className,
      )}
    />
  )
}

const ROW =
  'flex items-baseline justify-between gap-3 py-1.5 motion-safe:animate-telemetry-reveal'

/** TelemetryRow is one readout: an optional LED, a label and a tabular value. */
export function TelemetryRow({
  label,
  children,
  state,
}: {
  label: ReactNode
  children: ReactNode
  state?: TelemetryState
}) {
  return (
    <div className={ROW}>
      <dt className="flex items-center gap-2 text-xs text-muted-foreground">
        {state ? <TelemetryLed state={state} /> : null}
        {label}
      </dt>
      <dd className="min-w-0 text-right text-xs break-all text-foreground tabular-nums">
        {children}
      </dd>
    </div>
  )
}

/** TelemetryLink is a status row whose state is spelled out as a word . */
export function TelemetryLink({
  label,
  state,
  stateText,
}: {
  label: ReactNode
  state: TelemetryState
  stateText: string
}) {
  return (
    <TelemetryRow label={label} state={state}>
      <span data-state={state} className={cn('font-medium', STATE_TEXT[state])}>
        {stateText}
      </span>
    </TelemetryRow>
  )
}

/** TelemetryGauge is a segmented bar with its numeric reading as text beside the label. */
export function TelemetryGauge({
  label,
  fraction,
  valueText,
  state = 'ok',
  segments = 20,
}: {
  label: ReactNode
  /** Used share from 0 to 1. */
  fraction: number
  valueText: string
  state?: TelemetryState
  segments?: number
}) {
  const clamped = Math.min(
    1,
    Math.max(0, Number.isFinite(fraction) ? fraction : 0),
  )
  const lit = Math.round(clamped * segments)
  return (
    <div className={cn(ROW, 'flex-col items-stretch gap-1.5')}>
      <dt className="flex items-center justify-between gap-3 text-xs text-muted-foreground">
        <span className="flex items-center gap-2">
          <TelemetryLed state={state} />
          {label}
        </span>
        <span className="text-foreground tabular-nums">{valueText}</span>
      </dt>
      <dd
        role="meter"
        aria-label={typeof label === 'string' ? label : undefined}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(clamped * 100)}
        aria-valuetext={valueText}
        data-lit={lit}
        className="flex gap-px"
      >
        {Array.from({ length: segments }, (_, i) => (
          <span
            key={i}
            className={cn(
              'h-2 flex-1 rounded-[1px]',
              i < lit ? SEGMENT_ON[state] : 'bg-muted',
            )}
          />
        ))}
      </dd>
    </div>
  )
}
