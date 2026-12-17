import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, LinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'

/** Copies the current New app URL, which carries the picked source, form and step. */
export function CopyViewLink() {
  const { t } = useTranslation('newApp')
  const { copied, copy } = useCopyToClipboard()
  const label = copied ? t('viewLink.copied') : t('viewLink.copy')
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      aria-label={label}
      title={label}
      onClick={() => {
        copy(window.location.href)
      }}
    >
      {copied ? (
        <CheckGlassIcon className="size-5" aria-hidden="true" />
      ) : (
        <LinkGlassIcon className="size-5" aria-hidden="true" />
      )}
      <span className="hidden sm:inline">
        {copied ? t('viewLink.copied') : t('viewLink.short')}
      </span>
      <span className="sr-only" aria-live="polite">
        {copied ? t('viewLink.copied') : ''}
      </span>
    </Button>
  )
}

// ref: f8283b0fef22
