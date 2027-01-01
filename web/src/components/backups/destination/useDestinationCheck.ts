import { useState } from 'react'
import { useCheckBackupTarget } from '@/queries/backupTargetCheck'
import type { CreateBackupTargetRequest } from '@/types/backupTarget'

/** signature ignores the name, so renaming a tested destination keeps the result. */
function signature(request: CreateBackupTargetRequest): string {
  return JSON.stringify({ ...request, name: '' })
}

/** useDestinationCheck tests unsaved details; a result only counts while those details are unchanged. */
export function useDestinationCheck(request: CreateBackupTargetRequest | null) {
  const check = useCheckBackupTarget()
  const [tested, setTested] = useState('')
  const current = !!request && signature(request) === tested
  const report = current ? check.data : undefined
  return {
    report,
    error: current ? check.error : null,
    testing: check.isPending,
    passed: report?.ok === true,
    failed: current && (report?.ok === false || check.isError),
    stale: !current && tested !== '' && !check.isPending,
    fieldErrors: report?.fields ?? {},
    run() {
      if (!request) return
      setTested(signature(request))
      check.mutate(request)
    },
  }
}

export type DestinationCheck = ReturnType<typeof useDestinationCheck>

// ref: b501cbf5c6da
