import { CircleCheckGlassIcon, CircleXGlassIcon } from '@thesvg/ui-react'
import { DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { StatusPill } from './kit/StatusPill'
import { WizardStepFooter } from './kit/WizardStepFooter'
import type { NodeProvisionStatus } from '../types/nodeProvision'
import type { SSHNodeProvisionStatus } from '../types/nodeSSHProvision'
import { useTranslation } from 'react-i18next'
import { CodeBlock } from '@/components/ui/code-block'
import { sshFailureHint, type SSHTarget } from '../lib/sshFailureHint'

// Shared step chrome for AddNodeWizard.tsx's own region/size/details/
// confirm steps: a back arrow in the title, scrollable body, one
// Continue action. Split into its own file purely to keep
// AddNodeWizard.tsx itself under this project's 500-line file guideline.
export function StepShell({
  title,
  onBack,
  onContinue,
  continueDisabled,
  continueReason,
  continueLabel = 'Continue',
  children,
}: {
  title: string
  onBack: () => void
  onContinue: () => void
  continueDisabled?: boolean
  /** Explains why Continue is disabled; ignored while continueDisabled is falsy. */
  continueReason?: string
  continueLabel?: string
  children: React.ReactNode
}) {
  return (
    <>
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
      </DialogHeader>
      <div className="space-y-4">{children}</div>
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onBack}>
          Back
        </Button>
        <div className="min-w-0 sm:ml-auto">
          <WizardStepFooter
            canContinue={!continueDisabled}
            reason={continueDisabled ? continueReason : undefined}
            onContinue={onContinue}
            continueLabel={continueLabel}
            reasonId="add-node-continue-reason"
          />
        </div>
      </DialogFooter>
    </>
  )
}

const PROGRESS_STAGES: { status: NodeProvisionStatus; label: string }[] = [
  { status: 'creating', label: 'Creating server' },
  { status: 'booting', label: 'Booting' },
  { status: 'enrolling', label: 'Enrolling' },
  { status: 'ready', label: 'Ready' },
]

export function ProvisionProgress({
  status,
  failureReason,
}: {
  status: NodeProvisionStatus | undefined
  failureReason: string | undefined
}) {
  if (status === 'failed') {
    return (
      <Alert variant="destructive">
        <CircleXGlassIcon className="text-tone-danger" size="1.4em" />
        <AlertDescription>
          {failureReason ?? 'The provision failed.'}
        </AlertDescription>
      </Alert>
    )
  }
  const currentIndex = PROGRESS_STAGES.findIndex((s) => s.status === status)
  return (
    <ol className="space-y-2">
      {PROGRESS_STAGES.map((stage, i) => {
        const done = currentIndex > i || status === 'ready'
        const active = currentIndex === i && status !== 'ready'
        return (
          <li key={stage.status} className="flex items-center gap-2 text-sm">
            {done ? (
              <CircleCheckGlassIcon className="size-5 text-tone-success" />
            ) : (
              <span
                className={`size-4 rounded-full ring-1 ring-inset ${active ? 'ring-state-accent/60' : 'ring-foreground/15'}`}
              />
            )}
            <span
              className={
                done || active ? 'text-foreground' : 'text-muted-foreground'
              }
            >
              {stage.label}
            </span>
            {active ? (
              <StatusPill tone="info" label="in progress" live size="sm" />
            ) : null}
          </li>
        )
      })}
    </ol>
  )
}

const SSH_PROGRESS_STAGES: { status: SSHNodeProvisionStatus; label: string }[] =
  [
    { status: 'connecting', label: 'Connecting' },
    { status: 'detecting', label: 'Detecting the host' },
    { status: 'installing', label: 'Installing the agent' },
    { status: 'enrolling', label: 'Enrolling' },
    { status: 'ready', label: 'Ready' },
  ]

// SSHProvisionProgress is ProvisionProgress's SSH-path counterpart: a
// different status vocabulary (SSHNodeProvisionStatus has no cloud
// "creating"/"booting" stages, but does reach "installing" in practice,
// unlike the cloud path, see that type's own doc comment), plus what a
// live SSH session gives that a cloud-init document never can: a
// detected OS/arch and a streamed install log, shown so this doesn't
// feel like a black box.
export function SSHProvisionProgress({
  status,
  detectedOS,
  detectedArch,
  log,
  failureReason,
  target,
}: {
  status: SSHNodeProvisionStatus | undefined
  detectedOS: string | undefined
  detectedArch: string | undefined
  log: string | undefined
  failureReason: string | undefined
  target?: SSHTarget
}) {
  if (status === 'failed') {
    return (
      <div className="space-y-3">
        <SSHFailureNotice reason={failureReason} target={target} />
        {log ? <SSHProvisionLog log={log} /> : null}
      </div>
    )
  }
  const currentIndex = SSH_PROGRESS_STAGES.findIndex((s) => s.status === status)
  return (
    <div className="space-y-3">
      <ol className="space-y-2">
        {SSH_PROGRESS_STAGES.map((stage, i) => {
          const done = currentIndex > i || status === 'ready'
          const active = currentIndex === i && status !== 'ready'
          return (
            <li key={stage.status} className="flex items-center gap-2 text-sm">
              {done ? (
                <CircleCheckGlassIcon className="size-5 text-tone-success" />
              ) : (
                <span
                  className={`size-4 rounded-full ring-1 ring-inset ${active ? 'ring-state-accent/60' : 'ring-foreground/15'}`}
                />
              )}
              <span
                className={
                  done || active ? 'text-foreground' : 'text-muted-foreground'
                }
              >
                {stage.label}
              </span>
              {active ? (
                <StatusPill tone="info" label="in progress" live size="sm" />
              ) : null}
            </li>
          )
        })}
      </ol>
      {detectedOS ? (
        <p className="text-xs text-muted-foreground">
          Detected{' '}
          <span className="font-mono text-foreground">{detectedOS}</span>
          {detectedArch ? ` (${detectedArch})` : null}
        </p>
      ) : null}
      {log ? <SSHProvisionLog log={log} /> : null}
    </div>
  )
}

function SSHProvisionLog({ log }: { log: string }) {
  return (
    <pre className="max-h-40 overflow-y-auto rounded-lg bg-muted/40 p-2 ring-1 ring-foreground/10 font-mono text-xs whitespace-pre-wrap text-muted-foreground">
      {log}
    </pre>
  )
}

// Plain words first, the raw reason underneath, and one command to check it.
function SSHFailureNotice({
  reason,
  target,
}: {
  reason: string | undefined
  target?: SSHTarget
}) {
  const { t } = useTranslation('nodes')
  const hint = sshFailureHint(reason, target)
  return (
    <Alert variant="destructive">
      <CircleXGlassIcon className="text-tone-danger" size="1.4em" />
      <AlertDescription className="space-y-2">
        <p>
          {hint
            ? t(`sshFailure.${hint.kind}`)
            : (reason ?? t('sshFailure.fallback'))}
        </p>
        {hint && reason ? (
          <p className="break-words font-mono text-xs text-muted-foreground">
            {reason}
          </p>
        ) : null}
        {hint?.command ? (
          <>
            <p className="text-xs">{t('sshFailure.tryCommand')}</p>
            <CodeBlock code={hint.command} wrap wrapToggle={false} />
          </>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}
