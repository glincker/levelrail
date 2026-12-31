import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  FingerprintPatternGlassIcon,
  PlayGlassIcon,
  PlusGlassIcon,
  ShieldCheckGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  isPasskeySupported,
  usePasskeys,
  useTestPasskey,
} from '../queries/passkeys'
import { DASHBOARD_URL_ANCHOR } from '../queries/dashboardUrl'
import { loginOptionsQueryOptions } from '../queries/signIn'
import { classifyPasskeyError } from '@/lib/passkeyErrors'
import { passkeyBlock } from '@/lib/passkeyHost'
import { Button, buttonVariants } from '@/components/ui/button'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { SecurityRow } from './account/AccountCardStates'
import { AddPasskeyDialog } from './passkeys/AddPasskeyDialog'
import { PasskeyRow } from './passkeys/PasskeyRow'

export function PasskeysRow({
  id,
  defaultExpanded = false,
}: {
  id: string
  defaultExpanded?: boolean
}) {
  const { t } = useTranslation('passkeys')
  const { t: ts } = useTranslation('settings')
  const panelId = useId()
  // The security rail deep links here, so arrive with the list already open.
  const [expanded, setExpanded] = useState(
    () => defaultExpanded || window.location.hash === `#${id}`,
  )
  const { data: passkeys } = usePasskeys()
  const [addOpen, setAddOpen] = useState(false)
  const test = useTestPasskey()
  const options = useQuery(loginOptionsQueryOptions())
  // Plain HTTP hides WebAuthn, so say HTTPS rather than "unsupported browser".
  const blocked =
    passkeyBlock(
      options.data,
      window.location.hostname,
      window.isSecureContext,
    ) ?? (window.isSecureContext === false ? 'insecure' : null)
  const supported = isPasskeySupported()
  const usable = supported && !blocked
  const count = passkeys.length

  return (
    <SecurityRow
      id={id}
      icon={<FingerprintPatternGlassIcon />}
      title={t('card.title')}
      info={t('card.description')}
      on={count > 0}
      badge={
        count > 0 ? ts('accountPage.signIn.on') : ts('accountPage.signIn.off')
      }
      hint={
        blocked
          ? t(`blocked.${blocked}`, {
              rpId: options.data?.passkey_rp_id ?? '',
              host: window.location.hostname,
            })
          : !supported
            ? t('errors.unsupported')
            : count > 0
              ? t('card.statusEnabled', { count })
              : undefined
      }
      actions={
        <>
          {blocked ? (
            <Link
              to="/settings/platform/addresses"
              hash={DASHBOARD_URL_ANCHOR}
              className={buttonVariants({ variant: 'tinted', size: 'sm' })}
              aria-label={ts('accountPage.signIn.setUpLabel', {
                name: t('card.title'),
              })}
            >
              {ts('accountPage.signIn.setUp')}
            </Link>
          ) : null}
          {count > 0 ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              aria-expanded={expanded}
              aria-controls={panelId}
              onClick={() => setExpanded((v) => !v)}
            >
              {ts('accountPage.signIn.manage')}
            </Button>
          ) : blocked ? null : (
            <Button
              type="button"
              size="sm"
              variant="tinted"
              aria-label={t('card.add')}
              disabled={!usable}
              onClick={() => setAddOpen(true)}
            >
              {ts('accountPage.signIn.add')}
            </Button>
          )}
        </>
      }
    >
      {count > 0 && expanded ? (
        <div id={panelId} className="space-y-3 sm:pl-13">
          <ul className="divide-y divide-border">
            {passkeys.map((p) => (
              <PasskeyRow
                key={p.id}
                passkey={p}
                isLast={passkeys.length === 1}
                onAddAnother={() => {
                  setAddOpen(true)
                }}
              />
            ))}
          </ul>
          {passkeys.length === 1 ? (
            <Alert>
              <ShieldCheckGlassIcon
                className="text-tone-success"
                size="1.4em"
              />
              <AlertTitle>{t('nudge.backupTitle')}</AlertTitle>
              <AlertDescription className="space-y-2">
                <p>{t('nudge.backupBody')}</p>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setAddOpen(true)
                  }}
                >
                  <PlusGlassIcon size="1.4em" />
                  {t('nudge.backupAction')}
                </Button>
              </AlertDescription>
            </Alert>
          ) : null}
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={!usable}
              onClick={() => {
                setAddOpen(true)
              }}
            >
              <PlusGlassIcon size="1.4em" />
              {t('card.add')}
            </Button>
            <Button
              type="button"
              variant="ghost"
              disabled={!usable || test.isPending}
              onClick={() => {
                test.reset()
                test.mutate()
              }}
            >
              <PlayGlassIcon size="1.4em" />
              {test.isPending ? t('card.testing') : t('card.test')}
            </Button>
          </div>
          {test.isSuccess ? (
            <Alert role="status">
              <CircleCheckGlassIcon
                className="text-tone-success"
                size="1.4em"
              />
              <AlertDescription>{t('card.testOk')}</AlertDescription>
            </Alert>
          ) : null}
          {test.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertTitle>{t('card.testFailedTitle')}</AlertTitle>
              <AlertDescription className="space-y-2">
                <p>{t(`errors.${classifyPasskeyError(test.error)}`)}</p>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    test.reset()
                    test.mutate()
                  }}
                >
                  {t('card.retry')}
                </Button>
              </AlertDescription>
            </Alert>
          ) : null}
        </div>
      ) : null}
      <AddPasskeyDialog open={addOpen} onOpenChange={setAddOpen} />
    </SecurityRow>
  )
}
