import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { StepUpDialog } from './env/StepUpDialog'
import { useAbilities } from '../hooks/useAbilities'
import { useRevealedValues } from '../hooks/useRevealedValues'
import { useStepUpGate } from '../hooks/useStepUpGate'
import { EnvApiError } from '../queries/envProtection'
import {
  revealPreviewGatePassword,
  useRotatePreviewGatePassword,
} from '../queries/previewPolicy'
import type { PreviewPolicy } from '../types/previewEnvironment'

const PASSWORD_KEY = 'gate-password'
const USER_KEY = 'gate-username'
// Used when the server omits hide_after_seconds.
const FALLBACK_HIDE_SECONDS =
  Number(import.meta.env.VITE_PREVIEW_GATE_HIDE_SECONDS) || 30

// KeptGateDomains names the preview hosts a password change skipped.
export function KeptGateDomains({ domains }: { domains: string[] }) {
  const { t } = useTranslation('previews')
  if (domains.length === 0) return null
  return (
    <p className="text-sm break-words text-muted-foreground" role="status">
      {t('gate.keptDomains', { domains: domains.join(', ') })}
    </p>
  )
}

// PreviewGatePasswordRow shows whether the preview password is generated,
// and lets a holder of read:sensitive reveal it (step up first) and a holder
// of write:sensitive rotate it. The revealed value lives in component state.
export function PreviewGatePasswordRow({
  appName,
  policy,
}: {
  appName: string
  policy: PreviewPolicy
}) {
  const { t } = useTranslation('previews')
  const { can } = useAbilities()
  const revealed = useRevealedValues()
  const rotate = useRotatePreviewGatePassword(appName)
  const [shown, setShown] = useState(false)
  const [warnDomains, setWarnDomains] = useState<string[]>([])
  const [keptDomains, setKeptDomains] = useState<string[]>([])

  const showError = useCallback(
    (error: unknown) => {
      const text =
        error instanceof EnvApiError &&
        error.code === 'gate_password_not_generated'
          ? t('gate.notGenerated')
          : error instanceof Error
            ? error.message
            : t('gate.revealError')
      toast.add({ title: text, type: 'error' })
    },
    [t],
  )
  const gate = useStepUpGate(showError)
  const { hideAll } = revealed

  // Another app or a policy change must not leave a stale secret on screen.
  useEffect(() => {
    return () => {
      hideAll()
    }
  }, [appName, hideAll])

  const password = revealed.values[PASSWORD_KEY]
  const username = revealed.values[USER_KEY] ?? policy.gate_username
  const isOpen = password !== undefined
  const generated = policy.gate_generated === true
  const canReveal = can('read:sensitive')
  const canRotate = can('write:sensitive')

  function reveal() {
    void gate.guard(
      { action: 'reveal', app: appName },
      async () => {
        const res = await revealPreviewGatePassword(appName)
        const seconds = res.hideAfterSeconds || FALLBACK_HIDE_SECONDS
        revealed.reveal(USER_KEY, res.username, seconds)
        revealed.reveal(PASSWORD_KEY, res.password, seconds)
      },
      appName,
    )
  }

  function hide() {
    revealed.hideAll()
    setShown(false)
  }

  function copy(value: string) {
    void navigator.clipboard.writeText(value).then(() => {
      toast.add({ title: t('gate.copied'), type: 'success' })
    })
  }

  function runRotate(close: () => void) {
    void gate.guard(
      { action: 'manage', app: appName },
      async () => {
        const res = await rotate.mutateAsync()
        hide()
        close()
        setWarnDomains(res.failedDomains)
        setKeptDomains(res.keptDomains)
        toast.add({
          title: t('gate.rotated', { count: res.previewsUpdated }),
          type: res.failedDomains.length > 0 ? 'warning' : 'success',
        })
      },
      appName,
    )
  }

  return (
    <div className="space-y-2 sm:col-span-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-sm font-medium text-foreground">
          {t('gate.label')}
        </span>
        <span className="text-sm text-muted-foreground">
          {generated ? t('gate.generated') : t('gate.custom')}
        </span>
        {generated && !isOpen ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="max-sm:min-h-8"
            disabled={!canReveal}
            title={canReveal ? undefined : t('gate.needsReadSensitive')}
            onClick={reveal}
          >
            {t('gate.reveal')}
          </Button>
        ) : null}
        {generated ? (
          <ConfirmAction
            title={t('gate.rotateTitle')}
            consequences={[
              t('gate.rotateConsequenceUpdate'),
              t('gate.rotateConsequenceLinks'),
            ]}
            confirmLabel={t('gate.rotate')}
            pendingLabel={t('gate.rotating')}
            pending={rotate.isPending}
            error={rotate.error?.message ?? null}
            onOpenChange={() => {
              rotate.reset()
            }}
            onConfirm={runRotate}
            trigger={(open) => (
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="max-sm:min-h-8"
                disabled={!canRotate}
                title={canRotate ? undefined : t('gate.needsWriteSensitive')}
                onClick={open}
              >
                {t('gate.rotate')}
              </Button>
            )}
          />
        ) : null}
      </div>
      {isOpen ? (
        <div className="flex flex-wrap items-center gap-2">
          <Input
            readOnly
            aria-label={t('lifecycle.exposure.gateUsername')}
            className="w-40"
            value={username}
          />
          <Input
            readOnly
            aria-label={t('lifecycle.exposure.gatePassword')}
            className="w-56 font-mono"
            type={shown ? 'text' : 'password'}
            value={password}
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="max-sm:min-h-8"
            aria-pressed={shown}
            onClick={() => {
              setShown((s) => !s)
            }}
          >
            {shown ? t('gate.hideValue') : t('gate.show')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="max-sm:min-h-8"
            onClick={() => {
              copy(password)
            }}
          >
            {t('gate.copy')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="max-sm:min-h-8"
            onClick={hide}
          >
            {t('gate.hide')}
          </Button>
        </div>
      ) : null}
      {warnDomains.length > 0 ? (
        <p className="text-sm text-warning" role="status">
          {t('gate.failedDomains', { domains: warnDomains.join(', ') })}
        </p>
      ) : null}
      <KeptGateDomains domains={keptDomains} />
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        subject={gate.pending?.subject}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </div>
  )
}

// ref: 008b82c5bcfa
