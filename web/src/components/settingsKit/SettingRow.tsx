import type { ReactNode } from 'react'
import { InfoTip } from '../kit/InfoTip'
import { cn } from '@/lib/utils'

export interface SettingRowProps {
  id?: string
  label: ReactNode
  /** Id of the control the label names; omit when the control labels itself. */
  htmlFor?: string
  /** One short line under the label. */
  hint?: ReactNode
  /** Longer explanation, behind an info popover. */
  info?: ReactNode
  infoLabel?: string
  /** Live state next to the control, such as a StatusPill. */
  status?: ReactNode
  control?: ReactNode
  /** Dims the text when the setting cannot change yet. */
  disabled?: boolean
  /** The action that unblocks a disabled setting, shown in place. */
  fix?: ReactNode
  /** Dependent fields, shown under the row. */
  children?: ReactNode
  className?: string
}

/** One compact settings line: label and hint on the left, state and control aligned right. */
export function SettingRow({
  id,
  label,
  htmlFor,
  hint,
  info,
  infoLabel,
  status,
  control,
  disabled = false,
  fix,
  children,
  className,
}: SettingRowProps) {
  return (
    <div
      id={id}
      data-disabled={disabled || undefined}
      className={cn('scroll-mt-20 px-4 py-3', className)}
    >
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-4">
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5">
            {htmlFor ? (
              <label
                htmlFor={htmlFor}
                className={cn(
                  'text-sm font-medium text-foreground',
                  disabled && 'text-muted-foreground',
                )}
              >
                {label}
              </label>
            ) : (
              <span
                className={cn(
                  'text-sm font-medium text-foreground',
                  disabled && 'text-muted-foreground',
                )}
              >
                {label}
              </span>
            )}
            {info ? (
              <InfoTip label={infoLabel} compact>
                {info}
              </InfoTip>
            ) : null}
          </div>
          {hint ? (
            <div className="mt-0.5 text-xs text-muted-foreground">{hint}</div>
          ) : null}
          {fix ? (
            <div className="mt-1.5 flex flex-wrap items-center gap-2 text-xs">
              {fix}
            </div>
          ) : null}
        </div>
        {status || control ? (
          <div className="flex shrink-0 flex-wrap items-center gap-2 sm:justify-end">
            {status}
            {control}
          </div>
        ) : null}
      </div>
      {children ? <div className="mt-3">{children}</div> : null}
    </div>
  )
}

// ref: 999071d7018f
