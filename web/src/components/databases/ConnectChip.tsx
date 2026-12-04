import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { useCopyText } from '../traffic/useCopyText'

/** A labelled connection value that copies on activation. */
export function ConnectChip({
  label,
  value,
}: Readonly<{ label: string; value: string }>) {
  const { t } = useTranslation('traffic')
  const { state, valueRef, copy } = useCopyText(value)
  const Mark = state === 'copied' ? CheckGlassIcon : CopyGlassIcon
  return (
    <button
      type="button"
      aria-label={`${t('copy.copyLabel', { label })}: ${value}`}
      onClick={() => void copy()}
      className="flex max-w-full min-w-0 items-center gap-1.5 rounded-md border border-border px-2 py-1 text-left hover:border-primary/50 focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
    >
      <span className="text-xs text-muted-foreground">{label}</span>
      <span ref={valueRef} className="min-w-0 truncate font-mono text-[13px]">
        {value}
      </span>
      <Mark
        size="1.2em"
        aria-hidden="true"
        className="shrink-0 text-muted-foreground"
      />
      <span className="sr-only" role="status" aria-live="polite">
        {state === 'copied' ? t('copy.copied') : ''}
      </span>
    </button>
  )
}

// ref: d82727bdd03b
