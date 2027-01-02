import { CircleCheckGlassIcon, CircleXGlassIcon } from '@thesvg/ui-react'
import { ModalFooter } from '@/components/ui/modal-shell'
import { StepHeader } from './addNode/WizardShell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '@/lib/apiError'
import { StatusPill } from './kit/StatusPill'
import { WizardStepFooter } from './kit/WizardStepFooter'
import type { NodeProvisionStatus } from '../types/nodeProvision'
import type { SSHNodeProvisionStatus } from '../types/nodeSSHProvision'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { bootstrapScriptsQueryOptions } from '../queries/bootstrapScripts'
import type { SSHTarget } from '../lib/sshFailureHint'
import { SSHFailureNotice } from './AddNodeWizardSSHVerify'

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
  continueLabel,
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
  const { t } = useTranslation('nodes')
  return (
    <>
      <StepHeader title={title} />
      <div className="space-y-4">{children}</div>
      <ModalFooter
        status={
          <Button type="button" variant="ghost" onClick={onBack}>
            {t('wizard.cloud.back')}
          </Button>
        }
      >
        <WizardStepFooter
          canContinue={!continueDisabled}
          reason={continueDisabled ? continueReason : undefined}
          onContinue={onContinue}
          continueLabel={continueLabel ?? t('wizard.cloud.continue')}
          reasonId="add-node-continue-reason"
        />
      </ModalFooter>
    </>
  )
}

// Hidden when there are no saved scripts, or the caller may not list them.
export function BootstrapScriptSelect({
  value,
  onChange,
}: {
  value: string
  onChange: (id: string) => void
}) {
  const { t } = useTranslation('nodes')
  const scripts = useQuery({ ...bootstrapScriptsQueryOptions(), retry: false })
  const hidden =
    scripts.error instanceof ApiError &&
    (scripts.error.status === 403 || scripts.error.status === 404)
  if (scripts.isLoadingError && !hidden) {
    return (
      <LoadError
        title={t('wizard.cloud.scriptError')}
        error={scripts.error}
        onRetry={() => void scripts.refetch()}
      />
    )
  }
  if (!scripts.data?.length) return null
  return (
    <Field>
      <FieldLabel htmlFor="node-provision-script">
        {t('wizard.cloud.script')}
      </FieldLabel>
      <NativeSelect
        id="node-provision-script"
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      >
        <option value="">{t('wizard.cloud.scriptNone')}</option>
        {scripts.data.map((s) => (
          <option key={s.id} value={s.id}>
            {s.name}
          </option>
        ))}
      </NativeSelect>
      <FieldDescription>{t('wizard.cloud.scriptHint')}</FieldDescription>
    </Field>
  )
}

/** The chosen script's name for the review step. */
export function BootstrapScriptSummary({ id }: { id: string }) {
  const { t } = useTranslation('nodes')
  const scripts = useQuery({ ...bootstrapScriptsQueryOptions(), retry: false })
  if (!id) return null
  return (
    <>
      <dt className="text-muted-foreground">{t('wizard.cloud.script')}</dt>
      <dd className="break-all">
        {scripts.data?.find((s) => s.id === id)?.name ?? id}
      </dd>
    </>
  )
}

const PROGRESS_STAGES: {
  status: NodeProvisionStatus
  stage: 'creating' | 'booting' | 'enrolling' | 'ready'
}[] = [
  { status: 'creating', stage: 'creating' },
  { status: 'booting', stage: 'booting' },
  { status: 'enrolling', stage: 'enrolling' },
  { status: 'ready', stage: 'ready' },
]

export function ProvisionProgress({
  status,
  failureReason,
}: {
  status: NodeProvisionStatus | undefined
  failureReason: string | undefined
}) {
  const { t } = useTranslation('nodes')
  if (status === 'failed') {
    return (
      <Alert variant="destructive">
        <CircleXGlassIcon className="text-tone-danger" size="1.4em" />
        <AlertDescription>
          {failureReason ?? t('wizard.cloud.provisionFailed')}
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
              {t(`wizard.cloud.stage.${stage.stage}`)}
            </span>
            {active ? (
              <StatusPill
                tone="info"
                label={t('wizard.cloud.inProgress')}
                live
                size="sm"
              />
            ) : null}
          </li>
        )
      })}
    </ol>
  )
}

const SSH_PROGRESS_STAGES: {
  status: SSHNodeProvisionStatus
  stage: 'connecting' | 'detecting' | 'installing' | 'enrolling' | 'ready'
}[] = [
  { status: 'connecting', stage: 'connecting' },
  { status: 'detecting', stage: 'detecting' },
  { status: 'installing', stage: 'installing' },
  { status: 'enrolling', stage: 'enrolling' },
  { status: 'ready', stage: 'ready' },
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
  onRetry,
}: {
  status: SSHNodeProvisionStatus | undefined
  detectedOS: string | undefined
  detectedArch: string | undefined
  log: string | undefined
  failureReason: string | undefined
  target?: SSHTarget
  onRetry: () => void
}) {
  const { t } = useTranslation('nodes')
  if (status === 'failed') {
    return (
      <div className="space-y-3">
        <SSHFailureNotice
          message={failureReason}
          target={target}
          onRetry={onRetry}
        />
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
                {t(`wizard.ssh.stage.${stage.stage}`)}
              </span>
              {active ? (
                <StatusPill
                  tone="info"
                  label={t('wizard.ssh.inProgress')}
                  live
                  size="sm"
                />
              ) : null}
            </li>
          )
        })}
      </ol>
      {detectedOS ? (
        <p className="text-xs text-muted-foreground">
          {t('wizard.ssh.detected')}{' '}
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
