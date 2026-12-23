import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyText } from '../traffic/useCopyText'
import { TruncatedText } from '@/components/ui/TruncatedText'

/** Code with a filename header, inline copy and an optional footer. */
export function ConnectCodeBlock({
  filename,
  code,
  label,
  icon,
  footer,
}: Readonly<{
  filename: string
  code: string
  label: string
  icon?: ReactNode
  footer?: ReactNode
}>) {
  const { t } = useTranslation('traffic')
  const { state, valueRef, copy } = useCopyText(code)
  return (
    <div className="min-w-0 overflow-hidden rounded-lg border border-border bg-muted/40">
      <div className="flex items-center gap-2 border-b border-border py-1 pr-1 pl-3">
        {icon}
        <TruncatedText
          as="span"
          text={filename}
          className="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground"
        />
        <Button
          type="button"
          variant="ghost"
          size="xs"
          aria-label={t('copy.copyLabel', { label })}
          onClick={() => void copy()}
        >
          {state === 'copied' ? (
            <CheckGlassIcon size="1.4em" aria-hidden="true" />
          ) : (
            <CopyGlassIcon size="1.4em" aria-hidden="true" />
          )}
          {state === 'copied' ? t('copy.copied') : t('copy.copy')}
        </Button>
      </div>
      <pre
        aria-label={label}
        tabIndex={0}
        className="max-h-56 overflow-auto px-3 py-2 font-mono text-[13px] break-all whitespace-pre-wrap focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
      >
        <span ref={valueRef}>{code}</span>
      </pre>
      <p className="sr-only" role="status" aria-live="polite">
        {state === 'copied' ? t('copy.copied') : ''}
      </p>
      {state === 'manual' ? (
        <p className="px-3 pb-2 text-xs text-muted-foreground">
          {t('copy.fallback')}
        </p>
      ) : null}
      {footer ? (
        <div className="flex flex-wrap items-center gap-1.5 border-t border-border px-2 py-1.5">
          {footer}
        </div>
      ) : null}
    </div>
  )
}

// ref: b1f38e9e0d29
