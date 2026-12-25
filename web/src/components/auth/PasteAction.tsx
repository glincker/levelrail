import { ClipboardGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { AuthInputAction } from './AuthInput'

/** PasteAction fills a field from the clipboard; browsers only offer that over HTTPS or on localhost. */
export function PasteAction({
  onPaste,
  fieldId,
}: {
  onPaste: (text: string) => void
  /** Focused afterwards, and when the browser refuses, so a manual paste works at once. */
  fieldId: string
}) {
  const { t } = useTranslation('uiShared')
  const clipboard = navigator.clipboard as Clipboard | undefined
  if (typeof clipboard?.readText !== 'function') return null
  const paste = async () => {
    try {
      const text = (await clipboard.readText()).trim()
      if (text) onPaste(text)
    } catch {
      // Refused or empty: the focused field still takes the keyboard paste.
    }
    document.getElementById(fieldId)?.focus()
  }
  return (
    <AuthInputAction
      icon={ClipboardGlassIcon}
      label={t('pasteField')}
      onClick={() => void paste()}
    />
  )
}

// ref: 8725301ab1a3
