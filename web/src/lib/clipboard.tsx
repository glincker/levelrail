import { toast } from '@/components/ui/toast'
import { translateShared } from '@/lib/activeLocale'
import { COPY_FEEDBACK_MS } from '@/lib/copyFeedback'

export interface CopyOptions {
  /** Success message; defaults to "Copied". */
  title?: string
  /** For secrets: the failure toast shows this and leaves the copied text out. */
  secretFailureTitle?: string
}

// Plain HTTP has no navigator.clipboard. The textarea must sit inside the open dialog or its focus trap steals the selection.
function legacyCopy(text: string): boolean {
  if (typeof document.execCommand !== 'function') return false
  const active = document.activeElement as HTMLElement | null
  const dialogs = document.querySelectorAll<HTMLElement>(
    '[role="dialog"], [role="alertdialog"]',
  )
  const host =
    active?.closest<HTMLElement>('[role="dialog"], [role="alertdialog"]') ??
    dialogs[dialogs.length - 1] ??
    document.body
  const area = document.createElement('textarea')
  area.value = text
  area.readOnly = true
  area.setAttribute('aria-hidden', 'true')
  area.className = 'fixed top-0 left-0 size-px opacity-0'
  host.appendChild(area)
  try {
    area.focus({ preventScroll: true })
    area.select()
    area.setSelectionRange(0, text.length)
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    area.remove()
    active?.focus({ preventScroll: true })
  }
}

async function write(text: string): Promise<boolean> {
  // Without the async API, stay synchronous so the click still counts as a user gesture.
  if (!navigator.clipboard?.writeText) return legacyCopy(text)
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return legacyCopy(text)
  }
}

/** The one way to copy: toasts the outcome and resolves false (never rejects) when nothing was copied. */
export async function copyText(
  text: string,
  onCopied?: () => void,
  { title, secretFailureTitle }: CopyOptions = {},
): Promise<boolean> {
  const ok = await write(text)
  if (ok) {
    toast.add({
      id: 'clipboard',
      type: 'success',
      title: title ?? translateShared('common:clipboard.copied', 'Copied'),
      timeout: COPY_FEEDBACK_MS * 2,
    })
    onCopied?.()
  } else {
    toast.add({
      id: 'clipboard',
      type: 'error',
      timeout: 0,
      title:
        secretFailureTitle ??
        translateShared(
          'common:clipboard.failed',
          'Could not copy. Select the text below.',
        ),
      description: secretFailureTitle ? undefined : (
        <span
          data-base-ui-swipe-ignore
          className="block max-h-24 overflow-auto font-mono text-xs break-all whitespace-pre-wrap select-all"
        >
          {text}
        </span>
      ),
    })
  }
  return ok
}
