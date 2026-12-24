import { useEffect } from 'react'
import { useBlocker } from '@tanstack/react-router'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

// An ended session must still reach sign in.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

/** Asks before a run that is still sending is left behind. */
export function LeaveRunDialog({
  running,
  title,
  description,
  stay,
  leave,
}: {
  running: boolean
  title: string
  description: string
  stay: string
  leave: string
}) {
  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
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
      title={title}
      description={description}
      confirmLabel={leave}
      cancelLabel={stay}
      tone="destructive"
      onConfirm={() => {
        if (blocker.status === 'blocked') blocker.proceed()
      }}
    />
  )
}

// ref: c99e06953645
