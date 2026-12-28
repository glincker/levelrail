import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useFinishSignIn } from '../queries/auth'
import {
  APPROVAL_RESUME_DEADLINE_MS,
  approvalPollDelay,
  isTransientPollError,
  pollLoginApproval,
} from '../queries/signIn'
import {
  ApprovalEnded,
  NewDeviceApprovalWait,
  Reconnecting,
} from './NewDeviceApprovalWait'
import { TwoFactorVerifyForm } from './TwoFactorVerifyForm'

// An OAuth sign-in held for approval lands on /login?approval=<id>; the
// first poll, bound to this browser's cookie, supplies the number to show.
export function ResumedApprovalWait({
  approvalId,
  onBack,
  onUseCode,
}: {
  approvalId: string
  onBack: () => void
  onUseCode: () => void
}) {
  const finish = useFinishSignIn()
  const [gaveUp, setGaveUp] = useState(false)
  const first = useQuery({
    enabled: !gaveUp,
    queryKey: ['auth', 'approval-resume', approvalId],
    queryFn: pollLoginApproval,
    staleTime: Number.POSITIVE_INFINITY,
    // The server answers 401 once nothing is waiting, which ends the retries.
    retry: (_, error) => isTransientPollError(error),
    retryDelay: (attempt, error) => approvalPollDelay(attempt + 1, error),
  })
  const data = first.data
  const waiting = first.isPending
  // A timer, not a retry count, so a request that never answers also ends.
  useEffect(() => {
    if (!waiting) return
    const id = window.setTimeout(() => {
      setGaveUp(true)
    }, APPROVAL_RESUME_DEADLINE_MS)
    return () => {
      window.clearTimeout(id)
    }
  }, [waiting])
  useEffect(() => {
    if (data?.status === 'approved' && data.username) {
      finish({ ...data, username: data.username })
    }
  }, [data, finish])
  if (first.isPending && !gaveUp) {
    return first.failureCount > 0 ? <Reconnecting /> : null
  }
  if (data?.status === 'approved' && data.mfa_required && data.mfa_token) {
    return <TwoFactorVerifyForm mfaToken={data.mfa_token} onBack={onBack} />
  }
  if (data?.status !== 'pending' || !data.expires_at) {
    return (
      <ApprovalEnded denied={data?.status === 'denied'} onStartAgain={onBack} />
    )
  }
  return (
    <NewDeviceApprovalWait
      approvalId={approvalId}
      expiresAt={data.expires_at}
      matchNumber={data.match_number ?? 0}
      onBack={onBack}
      onUseCode={onUseCode}
    />
  )
}
