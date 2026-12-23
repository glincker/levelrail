import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'

// Click copies the scope text; the live region announces it for screen readers.
export function CopyChip({
  scope,
  label,
}: Readonly<{ scope: string; label?: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const [copied, setCopied] = useState(false)
  const copy = () => {
    void copyText(scope, () => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    })
  }
  return (
    <button
      type="button"
      onClick={copy}
      aria-label={label ?? `${t('copyScope')}: ${scope}`}
      className="flex max-w-full items-center gap-1.5 rounded-md bg-muted px-2 py-1 text-left font-mono text-xs transition-colors duration-150 hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring motion-reduce:transition-none"
    >
      <span className="min-w-0 break-words">{scope}</span>
      {copied ? (
        <CheckGlassIcon className="size-3.5 shrink-0" />
      ) : (
        <CopyGlassIcon className="size-3.5 shrink-0 text-muted-foreground" />
      )}
      <span role="status" className="sr-only">
        {copied ? t('copied') : ''}
      </span>
    </button>
  )
}

// ref: cea0f3e23144
