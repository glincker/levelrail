import { useEffect, useState, type ReactElement } from 'react'
import { useTranslation } from 'react-i18next'
import { useRouter } from '@tanstack/react-router'
import {
  UnsavedGuardDialog,
  type ShouldBlockNav,
} from '@/components/UnsavedGuardDialog'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

// useUnsavedGuard(isDirty) blocks in-app nav and tab close while dirty; render the returned node.
// Pass plain `isDirty` and reset() the form after a save so it re-baselines. A clean form is never blocked.
export function useUnsavedGuard(
  isDirty: boolean,
  shouldBlock?: ShouldBlockNav,
): ReactElement | null {
  const router = useRouter({ warn: false })

  useEffect(() => {
    if (!isDirty) return
    const onBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault()
    }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => {
      window.removeEventListener('beforeunload', onBeforeUnload)
    }
  }, [isDirty])

  // No router (isolated component tests) means nothing to block; useBlocker needs one.
  return router ? (
    <UnsavedGuardDialog isDirty={isDirty} shouldBlock={shouldBlock} />
  ) : null
}

// For dialogs and in-page editors: closing asks first while dirty. Render `node` inside the dialog so it nests.
export function useDiscardConfirm(isDirty: boolean, onClose: () => void) {
  const { t } = useTranslation('common')
  const [asking, setAsking] = useState(false)
  const navGuard = useUnsavedGuard(isDirty)

  function requestClose() {
    if (isDirty) setAsking(true)
    else onClose()
  }

  const node = (
    <>
      {navGuard}
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={t('unsavedGuard.title')}
        description={t('unsavedGuard.description')}
        confirmLabel={t('unsavedGuard.discard')}
        cancelLabel={t('unsavedGuard.keep')}
        tone="destructive"
        onConfirm={() => {
          setAsking(false)
          onClose()
        }}
      />
    </>
  )
  return { requestClose, node }
}
