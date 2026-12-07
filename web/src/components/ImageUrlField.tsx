import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ApiError } from '../lib/apiError'
import { imageUploadErrorKey } from '../lib/imageUploadError'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { NAME_CHECK_DEBOUNCE_MS } from '../hooks/useNameFree'

export interface ImageUrlFieldProps {
  /** Resolves when the server imported the image. */
  onImport: (url: string) => Promise<unknown>
  onClose: () => void
  /** Called on a 404 so the caller hides the action for older servers. */
  onUnsupported: () => void
}

// Client-side syntax only; the server still decides what it may fetch.
function isHttpUrl(value: string): boolean {
  try {
    const u = new URL(value)
    return u.protocol === 'http:' || u.protocol === 'https:'
  } catch {
    return false
  }
}

// Small inline field shared by the profile photo and the organization banner.
export function ImageUrlField({
  onImport,
  onClose,
  onUnsupported,
}: ImageUrlFieldProps) {
  const { t } = useTranslation('settings')
  const id = useId()
  const [url, setUrl] = useState('')
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const debouncedUrl = useDebouncedValue(url.trim(), NAME_CHECK_DEBOUNCE_MS)
  const syntaxError =
    debouncedUrl !== '' && !isHttpUrl(debouncedUrl)
      ? t('imageUpload.urlInvalid')
      : ''
  const shownError = error || syntaxError

  async function submit() {
    if (url.trim() === '') return
    setPending(true)
    setError('')
    try {
      await onImport(url.trim())
      onClose()
    } catch (err) {
      if (err instanceof ApiError && err.status === 404 && !err.code) {
        onUnsupported()
        onClose()
        return
      }
      setError(t(imageUploadErrorKey(err)))
    } finally {
      setPending(false)
    }
  }

  return (
    <form
      className="flex max-w-md flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <Label htmlFor={id} className="sr-only">
        {t('imageUpload.urlLabel')}
      </Label>
      <Input
        id={id}
        type="url"
        value={url}
        autoFocus
        placeholder={t('imageUpload.urlPlaceholder')}
        aria-invalid={shownError !== ''}
        className="min-w-0 flex-1"
        onChange={(e) => setUrl(e.target.value)}
      />
      <Button
        type="submit"
        size="sm"
        disabled={pending || url.trim() === '' || syntaxError !== ''}
      >
        {t('imageUpload.import')}
      </Button>
      <Button type="button" size="sm" variant="outline" onClick={onClose}>
        {t('imageUpload.cancel')}
      </Button>
      {shownError ? (
        <p role="alert" className="basis-full text-xs text-tone-danger-fg">
          {shownError}
        </p>
      ) : null}
    </form>
  )
}
