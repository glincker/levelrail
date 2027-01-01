import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useCheckBackupTarget,
  type BackupTargetCheckReport,
} from '@/queries/backupTargetCheck'
import type { CreateBackupTargetRequest } from '@/types/backupTarget'

/** signature ignores the name, so renaming a tested destination keeps the result. */
function signature(request: CreateBackupTargetRequest): string {
  return JSON.stringify({ ...request, name: '' })
}

/** translateReport swaps the server's English sentence for the locale's, on the message and its field. */
function translateReport(
  report: BackupTargetCheckReport,
  translate: (code: string, setting?: string) => string,
): BackupTargetCheckReport {
  if (!report.code) return report
  const message = translate(report.code, report.setting) || report.message
  const fields =
    report.fields &&
    Object.fromEntries(
      Object.entries(report.fields).map(([name, text]) => [
        name,
        text === report.message ? (message ?? text) : text,
      ]),
    )
  return { ...report, message, fields }
}

/** useDestinationCheck tests unsaved details; a result only counts while those details are unchanged. */
export function useDestinationCheck(request: CreateBackupTargetRequest | null) {
  const check = useCheckBackupTarget()
  const [tested, setTested] = useState('')
  const current = !!request && signature(request) === tested
  const { t } = useTranslation('backups')
  const report =
    current && check.data
      ? translateReport(check.data, (code, setting) =>
          t(`destinationTest.reason.${code}`, { setting, defaultValue: '' }),
        )
      : undefined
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
