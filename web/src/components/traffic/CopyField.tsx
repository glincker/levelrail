import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useCopyText } from './useCopyText'

export interface CopyFieldProps {
  value: string
  label: string
  mono?: boolean
  multiline?: boolean
  onCopied?: () => void
  className?: string
}

/** Read-only value with a copy button that falls back to selecting text. */
export function CopyField({
  value,
  label,
  mono = true,
  multiline = false,
  onCopied,
  className,
}: Readonly<CopyFieldProps>) {
  const { t } = useTranslation('traffic')
  const { state, valueRef, copy } = useCopyText(value, onCopied)

  const Tag = multiline ? 'pre' : 'code'
  return (
    <div className={cn('flex items-start gap-2', className)}>
      <div className="min-w-0 flex-1">
        <Tag
          aria-label={label}
          className={cn(
            'block rounded-md border border-border bg-muted/40 px-2.5 py-1.5 text-[13px]',
            mono && 'font-mono',
            multiline
              ? 'max-h-60 overflow-auto whitespace-pre-wrap break-all'
              : 'truncate',
          )}
        >
          <span ref={valueRef}>{value}</span>
        </Tag>
        <p className="sr-only" role="status" aria-live="polite">
          {state === 'copied' ? t('copy.copied') : ''}
        </p>
        {state === 'manual' ? (
          <p className="pt-1 text-xs text-muted-foreground">
            {t('copy.fallback')}
          </p>
        ) : null}
      </div>
      <Button
        type="button"
        variant="outline"
        size="sm"
        aria-label={t('copy.copyLabel', { label })}
        onClick={() => void copy()}
      >
        {state === 'copied' ? (
          <CheckGlassIcon size="1.4em" />
        ) : (
          <CopyGlassIcon size="1.4em" />
        )}
        {state === 'copied' ? t('copy.copied') : t('copy.copy')}
      </Button>
    </div>
  )
}
