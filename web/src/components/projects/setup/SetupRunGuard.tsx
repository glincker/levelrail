import { useEffect } from 'react'
import { useBlocker } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

// An ended session must still reach sign in.
const leavingThePage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

/** Asks before a run that is still writing is left behind. */
export function SetupRunGuard({ running }: { running: boolean }) {
  const t = useUntypedNamespaceT('projectSetup')
  const blocker = useBlocker({
    shouldBlockFn: leavingThePage,
    disabled: !running,
    enableBeforeUnload: false,
    withResolver: true,
  })
  useEffect(() => {
    if (!running) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
    }
  }, [running])
  return (
    <ConfirmDialog
      open={blocker.status === 'blocked'}
      onOpenChange={(open) => {
        if (!open && blocker.status === 'blocked') blocker.reset()
      }}
      title={t('leave.title')}
      description={t('leave.description')}
      confirmLabel={t('leave.leave')}
      cancelLabel={t('leave.stay')}
      tone="destructive"
      onConfirm={() => {
        if (blocker.status === 'blocked') blocker.proceed()
      }}
    />
  )
}

// ref: 19a2371be1d0
