import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

export interface FixButtonProps {
  label: string
  /** What it will do, including the exact value it writes. */
  effect: string
  /** The source query still reports the issue. */
  active: boolean
  /** Rejects on failure; should invalidate the source query on success. */
  onFix: () => Promise<unknown>
  confirm?: { title: string; consequences: [string, ...string[]] }
  /** The one primary step of a page. */
  primary?: boolean
  /** The requested work finished, so the button is offered again. */
  settled?: boolean
  /** Longest wait for the check; unset or 0 waits for the source. */
  timeoutMs?: number
}

type Phase = 'idle' | 'pending' | 'checking'

// "Checking the fix" ends when the source clears, the work settles or the wait runs out.
export function FixButton({
  label,
  effect,
  active,
  onFix,
  confirm,
  primary = false,
  settled = false,
  timeoutMs,
}: FixButtonProps) {
  const { t } = useTranslation('settingsKit')
  const effectId = useId()
  const [phase, setPhase] = useState<Phase>('idle')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (phase !== 'checking' || !timeoutMs) return
    const timer = setTimeout(() => setPhase('idle'), timeoutMs)
    return () => clearTimeout(timer)
  }, [phase, timeoutMs])

  // Reset so a recurring issue offers the button again.
  if ((!active || settled) && phase === 'checking') setPhase('idle')
  if (!active) return null

  async function run() {
    setPhase('pending')
    setError(null)
    try {
      await onFix()
      setPhase('checking')
    } catch (e) {
      setError(e instanceof Error ? e.message : t('fix.failed'))
      setPhase('idle')
    }
  }

  const button = (onClick: () => void) => (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            size="sm"
            variant={primary ? 'default' : 'outline'}
            disabled={phase === 'pending'}
            aria-describedby={effectId}
            onClick={onClick}
          />
        }
      >
        {label}
      </TooltipTrigger>
      <TooltipContent>{t('fix.willDo', { effect })}</TooltipContent>
    </Tooltip>
  )

  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <span id={effectId} className="sr-only">
        {t('fix.willDo', { effect })}
      </span>
      <span role="status" className="text-xs text-muted-foreground">
        {phase === 'checking' ? t('fix.checking') : null}
      </span>
      {phase === 'checking' ? null : confirm ? (
        <ConfirmAction
          trigger={button}
          title={confirm.title}
          consequences={confirm.consequences}
          confirmLabel={label}
          onConfirm={(close) => {
            close()
            void run()
          }}
        />
      ) : (
        button(() => void run())
      )}
      {error ? (
        <span role="alert" className="text-xs text-destructive">
          {error}
        </span>
      ) : null}
    </span>
  )
}

// ref: 019633cd3ab2
