import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { InfoTip } from '@/components/ui/info-tip'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import {
  ENCRYPTION_KEYS_STEP_UP_APP,
  useKeyBackupCheck,
  useKeyDrill,
  type KeyDrillReport,
  type KeyEscrowReport,
} from '../../queries/encryptionKeys'
import { StepUpDialog } from '../env/StepUpDialog'

const STEP_UP_SCOPE = {
  action: 'manage',
  app: ENCRYPTION_KEYS_STEP_UP_APP,
} as const

function DrillSummary({ report }: Readonly<{ report: KeyDrillReport }>) {
  const { t } = useTranslation('encryptionKeys')
  const c = report.candidate
  return (
    <Alert variant={report.failed > 0 ? 'destructive' : 'default'}>
      <AlertDescription className="space-y-1 text-sm">
        <p>
          {t('drill.summary', {
            total: report.total,
            ok: report.ok,
            failed: report.failed,
          })}
        </p>
        {report.failed_names.length > 0 ? (
          <p className="break-all">
            {t('drill.failedNames', { names: report.failed_names.join(', ') })}
          </p>
        ) : null}
        {c ? (
          <p>
            {c.same_as_active
              ? t('drill.candidateSame')
              : t('drill.candidate', {
                  unwrapped: c.unwrapped,
                  rewrap: c.rewrap_ok,
                  total: c.namespaces,
                })}
          </p>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}

const ESCROW_PROBLEM_KEYS = {
  not_found: 'escrow.problem.not_found',
  unreadable: 'escrow.problem.unreadable',
  not_a_master_key: 'escrow.problem.not_a_master_key',
  fingerprint_mismatch: 'escrow.problem.fingerprint_mismatch',
} as const

function escrowProblemKey(problem: string | undefined) {
  return (
    ESCROW_PROBLEM_KEYS[
      (problem ?? 'not_found') as keyof typeof ESCROW_PROBLEM_KEYS
    ] ?? ESCROW_PROBLEM_KEYS.not_found
  )
}

function EscrowSummary({ report }: Readonly<{ report: KeyEscrowReport }>) {
  const { t } = useTranslation('encryptionKeys')
  return (
    <Alert variant={report.match ? 'default' : 'destructive'}>
      <AlertDescription className="text-sm">
        {report.match
          ? t('escrow.match', { path: report.path })
          : t(escrowProblemKey(report.problem), { path: report.path })}
      </AlertDescription>
    </Alert>
  )
}

export function KeyDrillPanel() {
  const { t } = useTranslation('encryptionKeys')
  const drill = useKeyDrill()
  const check = useKeyBackupCheck()
  const [candidate, setCandidate] = useState('')
  const [backupPath, setBackupPath] = useState('')
  const [drillReport, setDrillReport] = useState<KeyDrillReport | null>(null)
  const [escrowReport, setEscrowReport] = useState<KeyEscrowReport | null>(null)

  const onGateError = useCallback(
    (e: unknown) =>
      toast.add({
        title: e instanceof Error ? e.message : t('errors.drill'),
        type: 'error',
      }),
    [t],
  )
  const gate = useStepUpGate(onGateError)

  const runDrill = () =>
    gate.guard(STEP_UP_SCOPE, async () => {
      setDrillReport(await drill.mutateAsync(candidate.trim()))
    })

  const runCheck = () =>
    gate.guard(STEP_UP_SCOPE, async () => {
      setEscrowReport(await check.mutateAsync(backupPath.trim()))
    })

  return (
    <div className="space-y-3">
      <h3 className="flex items-center gap-1.5 text-sm font-medium">
        {t('drill.title')}
        <InfoTip label={t('drill.title')}>{t('drill.description')}</InfoTip>
      </h3>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="flex gap-2">
          <Input
            aria-label={t('drill.candidateLabel')}
            placeholder={t('drill.candidatePlaceholder')}
            value={candidate}
            onChange={(e) => setCandidate(e.target.value)}
          />
          <Button
            variant="outline"
            size="sm"
            disabled={drill.isPending}
            onClick={() => void runDrill()}
          >
            {drill.isPending ? t('drill.running') : t('drill.run')}
          </Button>
        </div>
        <div className="flex gap-2">
          <Input
            aria-label={t('escrow.pathLabel')}
            placeholder={t('escrow.pathPlaceholder')}
            value={backupPath}
            onChange={(e) => setBackupPath(e.target.value)}
          />
          <Button
            variant="outline"
            size="sm"
            disabled={check.isPending}
            onClick={() => void runCheck()}
          >
            {check.isPending ? t('escrow.checking') : t('escrow.check')}
          </Button>
        </div>
      </div>
      {drillReport ? <DrillSummary report={drillReport} /> : null}
      {escrowReport ? <EscrowSummary report={escrowReport} /> : null}
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </div>
  )
}

// ref: cfae95a49a1a
