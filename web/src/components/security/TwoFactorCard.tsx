import { type FormEvent, lazy, Suspense, useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CircleCheckGlassIcon,
  CopyGlassIcon,
  KeyGlassIcon,
  ShieldCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  useConfirmTwoFactor,
  useDisableTwoFactor,
  useRegenerateRecoveryCodes,
  useSetupTwoFactor,
  twoFactorStatusQueryOptions,
} from '../../queries/twoFactor'
import { QrCode } from './QrCode'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  CardError,
  CardLoading,
  SecurityRow,
  SegmentMeter,
} from '../account/AccountCardStates'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'

// Loaded on demand: only an open codes step needs it, and the account route is near its budget.
const RecoveryCodesStep = lazy(async () => ({
  default: (await import('./RecoveryCodesStep')).RecoveryCodesStep,
}))

const TwoFactorIntroStep = lazy(async () => ({
  default: (await import('./TwoFactorIntroStep')).TwoFactorIntroStep,
}))

// A full set, as issued at setup and on regenerate.
const RECOVERY_CODE_SET = 10

function RecoveryCodesLeft({ count }: { count: number }) {
  const { t } = useTranslation('settings')
  const { t: tr } = useTranslation('accountRecovery')
  const low = count * 3 <= RECOVERY_CODE_SET
  return (
    <span className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1">
      <SegmentMeter
        value={count}
        total={Math.max(count, RECOVERY_CODE_SET)}
        tone={count === 0 ? 'danger' : low ? 'warning' : 'success'}
        className="h-1.5 w-24"
      />
      {t('accountPage.twoFactor.codesLeft', { count })}
      {low ? (
        <span className="basis-full">{tr('accountGaps.codesLow')}</span>
      ) : null}
    </span>
  )
}

// Reads GET /api/v1/auth/2fa (works with no master key configured) and
// branches into either the enable flow or the enabled-state actions.
// Setup/confirm/disable/regenerate all 501 without a master key, but
// that's surfaced per-dialog (each mutation's own error message), not
// hidden here: an operator who hasn't configured one yet should still
// see the feature and understand why it's unavailable, not have it
// silently missing from the page.
export function TwoFactorRow({ id }: { id: string }) {
  const { t } = useTranslation('settings')
  const {
    data: status,
    isPending,
    isError,
    isFetching,
    refetch,
  } = useQuery(twoFactorStatusQueryOptions())

  return (
    <SecurityRow
      id={id}
      icon={<ShieldCheckGlassIcon />}
      title={t('accountPage.twoFactor.title')}
      info={t('accountPage.twoFactor.description')}
      on={status?.enabled}
      badge={
        status
          ? status.enabled
            ? t('accountPage.signIn.on')
            : t('accountPage.signIn.off')
          : undefined
      }
      hint={
        status?.enabled ? (
          <RecoveryCodesLeft count={status.recovery_codes_remaining} />
        ) : undefined
      }
      actions={
        <>
          {status?.enabled ? (
            <>
              <RegenerateRecoveryCodesDialog />
              <DisableTwoFactorDialog />
            </>
          ) : null}
          {/* Stays mounted after enabling, or the status refetch drops the codes. */}
          {status ? (
            <EnableTwoFactorDialog
              enabled={status.enabled}
              linked={
                status.available !== false &&
                !status.enabled &&
                window.location.hash === `#${id}`
              }
            />
          ) : null}
        </>
      }
    >
      {isPending ? <CardLoading rows={1} /> : null}
      {isError ? (
        <CardError
          retrying={isFetching}
          onRetry={() => {
            void refetch()
          }}
        />
      ) : null}
    </SecurityRow>
  )
}

// A read-only value with a copy button, the same box-plus-copy-button
// shape CreateTokenDialog.tsx uses for a freshly minted token: this
// feature shows two of these (the setup key and the otpauth link) plus
// a grid of recovery codes, all copy-once-then-gone values.
function CopyableValue({ value, label }: { value: string; label: string }) {
  const { t } = useTranslation('settings')
  const { copied, copy } = useCopyToClipboard()
  return (
    <div className="space-y-1">
      <p className="text-xs font-medium text-muted-foreground">{label}</p>
      <div className="flex items-center gap-2 rounded-lg border border-input bg-muted/50 p-2">
        <code className="min-w-0 flex-1 overflow-x-auto text-xs break-all">
          {value}
        </code>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            copy(value)
          }}
        >
          {copied ? (
            <CheckGlassIcon size="1.4em" />
          ) : (
            <CopyGlassIcon size="1.4em" />
          )}
          {copied
            ? t('accountPage.twoFactor.copied')
            : t('accountPage.twoFactor.copy')}
        </Button>
      </div>
    </div>
  )
}

// Three steps in one dialog: intro, setup (secret plus a confirming code), then
// the recovery codes, shown exactly once. No secret exists until Continue.
function EnableTwoFactorDialog({
  enabled,
  linked,
}: {
  enabled: boolean
  /** Arrived through a deep link, so the dialog opens without another click. */
  linked: boolean
}) {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(linked)
  const [step, setStep] = useState<'intro' | 'setup' | 'recovery-codes'>(
    'intro',
  )
  const [code, setCode] = useState('')
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([])
  const setup = useSetupTwoFactor()
  const confirm = useConfirmTwoFactor()
  const formId = useId()
  // Holds focus while steps swap and load, or it would fall to the close button.
  const bodyRef = useRef<HTMLDivElement>(null)

  const [closeWarning, setCloseWarning] = useState(false)

  // Escape, outside click and X only warn here: the codes are shown once.
  function requestOpenChange(next: boolean) {
    if (!next && step === 'recovery-codes' && !closeWarning) {
      setCloseWarning(true)
      return
    }
    handleOpenChange(next)
  }

  function handleOpenChange(next: boolean) {
    setCloseWarning(false)
    setOpen(next)
    if (next) {
      setStep('intro')
      setCode('')
    } else {
      setup.reset()
      confirm.reset()
    }
  }

  function handleConfirm(e: FormEvent) {
    e.preventDefault()
    confirm.mutate(code, {
      onSuccess: (resp) => {
        setRecoveryCodes(resp.recovery_codes)
        setStep('recovery-codes')
      },
    })
  }

  function goTo(next: 'intro' | 'setup') {
    setStep(next)
    bodyRef.current?.focus()
  }

  function startSetup() {
    goTo('setup')
    // After Back, keep the secret: it may already be in the authenticator app.
    if (!setup.data) setup.mutate()
  }

  const inIntro = step === 'intro'
  const inSetup = step === 'setup'
  const done = step === 'recovery-codes'
  const backButton = (
    <Button type="button" variant="outline" onClick={() => goTo('intro')}>
      {t('accountPage.twoFactor.back')}
    </Button>
  )

  return (
    <>
      {enabled ? null : (
        <Button
          size="sm"
          variant="tinted"
          aria-label={t('accountPage.twoFactor.enable')}
          onClick={() => handleOpenChange(true)}
        >
          {t('accountPage.signIn.enable')}
        </Button>
      )}
      <ModalShell
        open={open}
        onOpenChange={requestOpenChange}
        size={done ? 'sm' : 'md'}
        expandable={false}
        initialFocus={bodyRef}
        logo={
          done ? (
            <CircleCheckGlassIcon className="size-6 text-tone-success" />
          ) : undefined
        }
        title={
          done
            ? t('accountPage.twoFactor.enabledTitle')
            : t('accountPage.twoFactor.setupTitle')
        }
        // The intro step brings its own, so its strings load with it.
        subtitle={
          inIntro
            ? undefined
            : inSetup
              ? t('accountPage.twoFactor.setupBody')
              : t('accountPage.twoFactor.recoveryBody')
        }
        aside={
          inSetup && setup.data ? (
            <>
              <QrCode value={setup.data.provisioning_uri} />
              <p className="text-center text-xs text-muted-foreground">
                {t('accountPage.twoFactor.qrFallback')}
              </p>
            </>
          ) : undefined
        }
      >
        <div ref={bodyRef} tabIndex={-1} className="outline-none">
          {inIntro ? (
            <Suspense fallback={<CardLoading rows={3} />}>
              <TwoFactorIntroStep
                cancelLabel={t('accountPage.twoFactor.cancel')}
                onCancel={() => handleOpenChange(false)}
                onContinue={startSetup}
              />
            </Suspense>
          ) : done ? (
            <Suspense fallback={<CardLoading rows={2} />}>
              <RecoveryCodesStep
                codes={recoveryCodes}
                closeWarning={closeWarning}
                confirmLabel={t('accountPage.twoFactor.saved')}
                onClose={() => {
                  handleOpenChange(false)
                }}
              />
            </Suspense>
          ) : setup.isPending ? (
            <CardLoading rows={2} />
          ) : setup.isError ? (
            <>
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
                  <span>{setup.error.message}</span>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      setup.mutate()
                    }}
                  >
                    {t('accountPage.retry')}
                  </Button>
                </AlertDescription>
              </Alert>
              <ModalFooter>{backButton}</ModalFooter>
            </>
          ) : setup.data ? (
            <form id={formId} onSubmit={handleConfirm} className="space-y-3">
              <CopyableValue
                value={setup.data.secret}
                label={t('accountPage.twoFactor.setupKey')}
              />
              <CopyableValue
                value={setup.data.provisioning_uri}
                label={t('accountPage.twoFactor.setupLink')}
              />
              <Field>
                <FieldLabel htmlFor="totp-confirm-code">
                  {t('accountPage.twoFactor.codeLabel')}
                </FieldLabel>
                <Input
                  id="totp-confirm-code"
                  autoComplete="one-time-code"
                  value={code}
                  onChange={(e) => {
                    setCode(e.target.value)
                  }}
                  placeholder={t('accountPage.twoFactor.codePlaceholder')}
                />
              </Field>
              {confirm.isError ? (
                <Alert variant="destructive">
                  <TriangleAlertGlassIcon
                    className="text-tone-warning"
                    size="1.7em"
                  />
                  <AlertDescription>{confirm.error.message}</AlertDescription>
                </Alert>
              ) : null}
              <ModalFooter>
                {backButton}
                <Button
                  type="submit"
                  form={formId}
                  disabled={confirm.isPending || code === ''}
                >
                  {confirm.isPending
                    ? t('accountPage.twoFactor.verifying')
                    : t('accountPage.twoFactor.verify')}
                </Button>
              </ModalFooter>
            </form>
          ) : null}
        </div>
      </ModalShell>
    </>
  )
}

// Regenerating replaces the whole recovery-code set (the backend
// invalidates every previously issued code), gated on a live TOTP code
// specifically, not a recovery code, so this can never consume one of
// the codes it's about to throw away.
function RegenerateRecoveryCodesDialog() {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)
  const [step, setStep] = useState<'confirm' | 'recovery-codes'>('confirm')
  const [code, setCode] = useState('')
  const [recoveryCodes, setRecoveryCodes] = useState<string[]>([])
  const regenerate = useRegenerateRecoveryCodes()
  const formId = useId()

  const [closeWarning, setCloseWarning] = useState(false)

  // Escape, outside click and X only warn here: the codes are shown once.
  function requestOpenChange(next: boolean) {
    if (!next && step === 'recovery-codes' && !closeWarning) {
      setCloseWarning(true)
      return
    }
    handleOpenChange(next)
  }

  function handleOpenChange(next: boolean) {
    setCloseWarning(false)
    setOpen(next)
    if (next) {
      setStep('confirm')
      setCode('')
    } else {
      regenerate.reset()
    }
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    regenerate.mutate(code, {
      onSuccess: (resp) => {
        setRecoveryCodes(resp.recovery_codes)
        setStep('recovery-codes')
      },
    })
  }

  const confirming = step === 'confirm'

  return (
    <>
      <Button
        size="sm"
        variant="outline"
        aria-label={t('accountPage.twoFactor.regenerate')}
        onClick={() => handleOpenChange(true)}
      >
        {t('accountPage.signIn.recoveryCodes')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={requestOpenChange}
        size="sm"
        logo={
          confirming ? (
            <KeyGlassIcon className="size-6" />
          ) : (
            <CircleCheckGlassIcon className="size-6 text-tone-success" />
          )
        }
        title={
          confirming
            ? t('accountPage.twoFactor.regenerate')
            : t('accountPage.twoFactor.regeneratedTitle')
        }
        subtitle={
          confirming
            ? t('accountPage.twoFactor.regenerateBody')
            : t('accountPage.twoFactor.regeneratedBody')
        }
      >
        {confirming ? (
          <form id={formId} onSubmit={handleSubmit} className="space-y-3">
            <Field>
              <FieldLabel htmlFor="regenerate-code">
                {t('accountPage.twoFactor.codeLabel')}
              </FieldLabel>
              <Input
                id="regenerate-code"
                autoComplete="one-time-code"
                value={code}
                onChange={(e) => {
                  setCode(e.target.value)
                }}
                placeholder={t('accountPage.twoFactor.codePlaceholder')}
              />
            </Field>
            {regenerate.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{regenerate.error.message}</AlertDescription>
              </Alert>
            ) : null}
            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  handleOpenChange(false)
                }}
              >
                {t('accountPage.twoFactor.cancel')}
              </Button>
              <Button
                type="submit"
                form={formId}
                disabled={regenerate.isPending || code === ''}
              >
                {regenerate.isPending
                  ? t('accountPage.twoFactor.regenerating')
                  : t('accountPage.twoFactor.regenerateAction')}
              </Button>
            </ModalFooter>
          </form>
        ) : (
          <Suspense fallback={<CardLoading rows={2} />}>
            <RecoveryCodesStep
              codes={recoveryCodes}
              closeWarning={closeWarning}
              confirmLabel={t('accountPage.twoFactor.done')}
              onClose={() => {
                handleOpenChange(false)
              }}
            />
          </Suspense>
        )}
      </ModalShell>
    </>
  )
}

// Deliberately re-verifies the second factor itself (a TOTP code or a
// recovery code), not the account password: internal/api's
// handleDisableTwoFactor doc comment explains why a password re-check
// would undermine the exact property 2FA exists to provide.
function DisableTwoFactorDialog() {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)
  const [useRecoveryCode, setUseRecoveryCode] = useState(false)
  const [code, setCode] = useState('')
  const disable = useDisableTwoFactor()
  const formId = useId()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (next) {
      setCode('')
      setUseRecoveryCode(false)
    } else {
      disable.reset()
    }
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    disable.mutate(useRecoveryCode ? { recoveryCode: code } : { code }, {
      onSuccess: () => handleOpenChange(false),
    })
  }

  return (
    <>
      <Button
        size="sm"
        variant="ghost"
        aria-label={t('accountPage.twoFactor.disable')}
        onClick={() => handleOpenChange(true)}
      >
        {t('accountPage.signIn.turnOff')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        logo={<TriangleAlertGlassIcon className="size-6 text-destructive" />}
        title={t('accountPage.twoFactor.disableTitle')}
        subtitle={t('accountPage.twoFactor.disableBody')}
      >
        <form id={formId} onSubmit={handleSubmit} className="space-y-3">
          <Field>
            <FieldLabel htmlFor="disable-code">
              {useRecoveryCode
                ? t('accountPage.twoFactor.recoveryCodeLabel')
                : t('accountPage.twoFactor.authCodeLabel')}
            </FieldLabel>
            <Input
              id="disable-code"
              autoComplete="one-time-code"
              value={code}
              onChange={(e) => {
                setCode(e.target.value)
              }}
              placeholder={
                useRecoveryCode
                  ? t('accountPage.twoFactor.recoveryPlaceholder')
                  : t('accountPage.twoFactor.codePlaceholder')
              }
            />
          </Field>
          <button
            type="button"
            className="text-xs text-muted-foreground hover:text-foreground"
            onClick={() => {
              setUseRecoveryCode((v) => !v)
              setCode('')
            }}
          >
            {useRecoveryCode
              ? t('accountPage.twoFactor.useAuthCode')
              : t('accountPage.twoFactor.useRecoveryCode')}
          </button>
          {disable.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{disable.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {t('accountPage.twoFactor.cancel')}
          </Button>
          <Button
            type="submit"
            form={formId}
            variant="destructive"
            disabled={disable.isPending || code === ''}
          >
            {disable.isPending
              ? t('accountPage.twoFactor.disabling')
              : t('accountPage.twoFactor.disableAction')}
          </Button>
        </ModalFooter>
      </ModalShell>
    </>
  )
}
