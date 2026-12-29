import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  ChevronDownGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useQuery } from '@tanstack/react-query'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { StepUpDialog } from '../env/StepUpDialog'
import { CopyLine } from '../LockedOutDialog'
import { ContainerNameHint } from '../ContainerNameHint'
import { useBrand } from '../../hooks/useBrand'
import {
  containerCommand,
  isContainerInstall,
  recoveryCommand,
  usernameArg,
} from '../../lib/cliCommand'
import { useAuthUsername } from '../../hooks/useAuthUsername'
import { loginOptionsQueryOptions } from '../../queries/signIn'
import { useErrorText } from '../../lib/errorText'
import { formatAbsolute } from '../../lib/dateFormat'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { EnvApiError } from '../../queries/envProtection'
import {
  RECOVERY_STEP_UP,
  useRecoveryStatus,
  useSendRecoveryTestEmail,
  type RecoveryFixId,
  type RecoveryLevel,
  type RecoveryPath,
  type TestEmailResult,
} from '../../queries/accountRecovery'

const LEVEL_BADGE: Record<
  RecoveryLevel,
  'success' | 'warning' | 'destructive'
> = { safe: 'success', at_risk: 'warning', exposed: 'destructive' }

function StateIcon({ state }: { state: RecoveryPath['state'] }) {
  if (state === 'ok')
    return <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
  if (state === 'warn')
    return <TriangleAlertGlassIcon className="text-tone-warning" size="1.4em" />
  return <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
}

// Typed server refusals get their own sentence, anything else falls through.
function useTestEmailError() {
  const { t } = useTranslation('accountRecovery')
  const errorText = useErrorText()
  return (err: unknown): string => {
    if (err instanceof EnvApiError) {
      if (err.status === 409) return t('testEmail.notConfigured')
      if (err.status === 400 && err.code === 'no_account_email')
        return t('testEmail.noAccountEmail')
    }
    return errorText(err).message
  }
}

// Server usage lines start with the binary name, which docker replaces.
function subcommand(usage: string): string {
  return usage.replace(/^(sudo )?\S+ /, '')
}

function FixAction({
  fix,
  busy,
  onSendTest,
}: {
  fix: RecoveryFixId
  busy: boolean
  onSendTest: () => void
}): ReactNode {
  const { t } = useTranslation('accountRecovery')
  const label = t(`fix.${fix}`)
  const link = buttonVariants({ variant: 'secondary', size: 'sm' })
  switch (fix) {
    case 'send_test_email':
      return (
        <Button
          type="button"
          variant="secondary"
          size="sm"
          disabled={busy}
          onClick={onSendTest}
        >
          {label}
        </Button>
      )
    case 'setup_email':
      return (
        <Link to="/settings/email" className={link}>
          {label}
        </Link>
      )
    case 'add_account_email':
      return (
        <Link to="/settings/account" className={link}>
          {label}
        </Link>
      )
    case 'regenerate_recovery_codes':
      return (
        <Link to="/settings/account" hash="two-factor" className={link}>
          {label}
        </Link>
      )
    case 'enable_login_code':
      return (
        <Link to="/settings/security" hash="code-login" className={link}>
          {label}
        </Link>
      )
    case 'invite_second_admin':
      return (
        <Link to="/settings/users" className={link}>
          {label}
        </Link>
      )
  }
}

export function AccountRecoveryCard() {
  const brand = useBrand()
  const options = useQuery(loginOptionsQueryOptions()).data
  const installKind = options?.install_kind
  const username = useAuthUsername()
  const inContainer = isContainerInstall(installKind)
  const { t } = useTranslation('accountRecovery')
  const { data } = useRecoveryStatus()
  const send = useSendRecoveryTestEmail()
  const failure = useTestEmailError()
  const [result, setResult] = useState<TestEmailResult | null>(null)
  const [error, setError] = useState<string | null>(null)
  const gate = useStepUpGate((err) => {
    setError(failure(err))
  })
  if (!data) return null
  // The server lists recovery codes only for an account with two-factor on.
  const twoFactorOn = data.paths.some((p) => p.id === 'mfa_recovery_codes')

  const resetCommand = (flags: string) =>
    recoveryCommand(
      brand,
      `recover-admin ${usernameArg(username ?? '')}${flags}`,
      options?.local_vm === true,
      installKind,
    )

  const runTest = async () => {
    setError(null)
    setResult(null)
    setResult(await send.mutateAsync())
  }
  const sendTest = () => {
    void gate.guard(RECOVERY_STEP_UP, runTest)
  }

  return (
    <div className="space-y-3">
      <Badge variant={LEVEL_BADGE[data.level]}>
        {t(`level.${data.level}`)}
      </Badge>
      <ul className="divide-y divide-border/60" aria-label={t('listLabel')}>
        {data.paths.map((path) => (
          <li
            key={path.id}
            className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2.5"
          >
            <span className="flex shrink-0 items-center">
              <StateIcon state={path.state} />
              <span className="sr-only">{t(`state.${path.state}`)}</span>
            </span>
            <div className="min-w-0 flex-1 basis-56">
              <p className="text-sm font-medium text-foreground">
                {t(`path.${path.id}.title`)}
              </p>
              <p className="text-xs text-muted-foreground">
                {t(`path.${path.id}.${path.state}`)}
              </p>
              {path.id === 'email_delivery' && data.delivery_verified_at ? (
                <p className="text-xs text-muted-foreground">
                  {t('verifiedAt', {
                    at: formatAbsolute(data.delivery_verified_at),
                  })}
                </p>
              ) : null}
            </div>
            {path.fix ? (
              <FixAction
                fix={path.fix}
                busy={send.isPending}
                onSendTest={sendTest}
              />
            ) : null}
          </li>
        ))}
      </ul>

      <div aria-live="polite" className="empty:border-0 empty:p-0">
        {result ? (
          <p className="mt-2 flex items-center gap-2 text-sm text-tone-success">
            <CheckGlassIcon size="1.4em" aria-hidden="true" />
            <span className="min-w-0">
              {t('testEmail.sent', {
                to: result.to,
                provider: result.provider,
                at: formatAbsolute(result.verified_at),
              })}
            </span>
          </p>
        ) : null}
        {error ? (
          <p role="alert" className="mt-2 text-sm text-tone-danger">
            {error}
          </p>
        ) : null}
      </div>

      {data.host_commands && data.host_commands.length > 0 ? (
        <Collapsible>
          <h3 className="text-sm font-medium text-foreground">
            {t('locked.title')}
          </h3>
          <p className="mt-1 text-xs text-muted-foreground">
            {t('locked.temporary')}{' '}
            {t(twoFactorOn ? 'locked.twoFactorOn' : 'locked.twoFactorOff')}
          </p>
          <p className="mt-2 mb-1 text-xs text-foreground">
            {t('locked.oneCommand')}
          </p>
          <CopyLine value={resetCommand('')} />
          {twoFactorOn ? (
            <>
              <p className="mt-2 mb-1 text-xs text-foreground">
                {t('locked.lostCommand')}
              </p>
              <CopyLine value={resetCommand(' --reset-2fa')} />
            </>
          ) : null}
          <CollapsibleTrigger
            className="group mt-2 w-auto"
            render={<Button type="button" variant="outline" size="sm" />}
          >
            {t('locked.show', { n: data.host_commands.length })}
            <ChevronDownGlassIcon
              size="1.4em"
              aria-hidden="true"
              className="transition-transform group-data-[panel-open]:rotate-180 motion-reduce:transition-none"
            />
          </CollapsibleTrigger>
          <CollapsiblePanel>
            <p className="mt-2 text-xs text-muted-foreground">
              {t('locked.body')}
            </p>
            <ul className="mt-2 space-y-2">
              {data.host_commands.map((cmd) => (
                <li key={cmd.name} className="space-y-1">
                  <TruncatedText
                    text={cmd.name}
                    className="block text-xs font-medium text-foreground"
                  />
                  <CopyLine
                    value={
                      inContainer
                        ? containerCommand(
                            brand,
                            subcommand(cmd.usage),
                            installKind,
                          )
                        : cmd.usage
                    }
                  />
                </li>
              ))}
            </ul>
            {inContainer ? <ContainerNameHint kind={installKind} /> : null}
          </CollapsiblePanel>
        </Collapsible>
      ) : null}

      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t('testEmail.stepUp')}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </div>
  )
}

// ref: d1c2df4c81f9
