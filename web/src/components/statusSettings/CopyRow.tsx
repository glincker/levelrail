import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { COPY_FEEDBACK_MS } from '../../lib/copyFeedback'

export function CopyRow({
  label,
  value,
  mono = true,
}: {
  label: string
  value: string
  mono?: boolean
}) {
  const { t } = useTranslation('statusPage')
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex items-center gap-2">
      <span className="w-20 shrink-0 text-xs sm:w-28 text-muted-foreground">
        {label}
      </span>
      <Input
        readOnly
        value={value}
        aria-label={label}
        className={
          mono ? 'h-8 min-w-0 font-mono text-xs' : 'h-8 min-w-0 text-xs'
        }
        onFocus={(e) => {
          e.currentTarget.select()
        }}
      />
      <Button
        type="button"
        size="icon-sm"
        variant="outline"
        aria-label={t('links.copy', { what: label })}
        onClick={() => {
          void copyText(value, () => {
            setCopied(true)
            window.setTimeout(() => {
              setCopied(false)
            }, COPY_FEEDBACK_MS)
          })
        }}
      >
        {copied ? (
          <CheckGlassIcon className="size-5" aria-hidden="true" />
        ) : (
          <CopyGlassIcon className="size-5" aria-hidden="true" />
        )}
        <span className="sr-only" aria-live="polite">
          {copied ? t('links.copied') : ''}
        </span>
      </Button>
    </div>
  )
}

// ref: f59322a24023
