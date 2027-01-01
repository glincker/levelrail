// Shared frame of the proxy setup flows: fixed provider in the header, one
// primary action, the reason it is disabled beside it, and Back.
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalShell } from '@/components/ui/modal-shell'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import type { ProxyProviderKind } from '../../queries/proxyIntegration'
import type { FieldError } from './flowModel'
import { ProviderMark } from './ProviderMark'
import { StepTrail } from './StepTrail'

export interface PrimaryAction {
  label: string
  onClick: () => void
  disabledReason?: string
  busy?: boolean
}

function ActionButton({
  action,
  reasonId,
}: {
  action: PrimaryAction
  reasonId: string
}) {
  const disabled = Boolean(action.disabledReason)
  return (
    <Button
      type="button"
      disabled={disabled || action.busy}
      aria-describedby={disabled ? reasonId : undefined}
      onClick={action.onClick}
    >
      {action.busy ? <LevelrailLoader size="row" decorative /> : null}
      {action.label}
    </Button>
  )
}

export function FlowShell({
  open,
  kind,
  onClose,
  onChange,
  steps,
  current,
  status,
  primary,
  commit,
  onBack,
  secondary,
  children,
}: {
  open: boolean
  kind: ProxyProviderKind
  onClose: () => void
  onChange: () => void
  steps?: string[]
  current?: number
  status?: string
  primary?: PrimaryAction
  // The write step. It stays on screen, disabled, until the diff was reviewed.
  commit?: PrimaryAction
  onBack?: () => void
  secondary?: React.ReactNode
  children: React.ReactNode
}) {
  const { t } = useTranslation('proxyPage')
  const { t: tp } = useTranslation('domainProxy')
  const proxy = tp(`proxyPicker.provider.${kind}`)
  const reasonId = useId()
  const reason = primary?.disabledReason ?? commit?.disabledReason
  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="lg"
      focusBody
      logo={<ProviderMark kind={kind} className="size-9" />}
      title={t('inFront.setupTitle', { proxy })}
      subtitle={
        <span className="flex flex-wrap items-center gap-x-2">
          {t(`inFront.does.${kind}`)}
          <button
            type="button"
            onClick={onChange}
            className="cursor-pointer rounded-sm underline underline-offset-2 outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            {t('flow.change')}
          </button>
        </span>
      }
      footerStatus={
        reason ? (
          <span id={reasonId} role="status">
            {reason}
          </span>
        ) : (
          status
        )
      }
      footer={
        <>
          {onBack ? (
            <Button type="button" variant="ghost" onClick={onBack}>
              {t('flow.back')}
            </Button>
          ) : null}
          {secondary}
          {primary ? (
            <ActionButton action={primary} reasonId={reasonId} />
          ) : null}
          {commit ? <ActionButton action={commit} reasonId={reasonId} /> : null}
        </>
      }
    >
      <div className="space-y-4">
        {steps ? (
          <StepTrail
            label={t('inFront.progress')}
            steps={steps}
            current={current ?? 0}
          />
        ) : null}
        {children}
      </div>
    </ModalShell>
  )
}

export function FlowField({
  label,
  hint,
  value,
  error,
  onChange,
}: {
  label: string
  hint: string
  value: string
  error: FieldError | null
  onChange: (value: string) => void
}) {
  const { t } = useTranslation('proxyPage')
  const id = useId()
  return (
    <div className="min-w-0 space-y-1">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-invalid={error ? true : undefined}
        aria-describedby={`${id}-hint`}
        className="font-mono"
      />
      <p
        id={`${id}-hint`}
        className={
          error ? 'text-xs text-destructive' : 'text-xs text-muted-foreground'
        }
      >
        {error ? t(`flow.errors.${error}`) : hint}
      </p>
    </div>
  )
}

// ref: 9fb145929442
