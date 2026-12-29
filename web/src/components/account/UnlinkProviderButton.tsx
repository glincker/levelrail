import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import {
  useUnlinkProvider,
  type AccountApiError,
  type LinkedAccounts,
} from '../../queries/accountSelf'
import { LINKED_ACCOUNTS_STEP_UP } from '../../queries/envProtection'
import { StepUpDialog } from '../env/StepUpDialog'

export const ACCOUNT_PASSWORD_ANCHOR = 'account-password'
export const ACCOUNT_PASSKEYS_ANCHOR = 'passkeys'
const SSO_REQUIRED = 'sso_required_method'

function jumpTo(id: string, close: () => void) {
  close()
  document.getElementById(id)?.scrollIntoView({ behavior: 'smooth' })
}

export function UnlinkProviderButton({
  provider,
  label,
  canUnlink,
  blockedReason,
  proof,
  onError,
}: {
  provider: string
  label: string
  canUnlink: boolean
  blockedReason?: string
  proof: LinkedAccounts['proof']
  onError: (error: AccountApiError) => void
}) {
  const { t } = useTranslation('account')
  const unlink = useUnlinkProvider()
  const [open, setOpen] = useState(false)
  const [proving, setProving] = useState(false)
  const [serverBlocked, setServerBlocked] = useState<string | null>(null)

  const lastWayIn = serverBlocked !== null || !canUnlink
  const ssoOnly = (serverBlocked ?? blockedReason) === SSO_REQUIRED

  const close = () => setOpen(false)
  const run = () => {
    unlink.mutate(provider, {
      onSuccess: () => {
        close()
        toast.add({
          title: t('unlink.done', { provider: label }),
          type: 'success',
        })
      },
      onError: (e) => {
        if (e.code === 'last_sign_in_method' || e.code === SSO_REQUIRED) {
          setServerBlocked(e.code)
          setOpen(true)
          return
        }
        close()
        onError(e)
      },
    })
  }

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        aria-label={t('unlink.actionLabel', { provider: label })}
        onClick={() => {
          setServerBlocked(null)
          setOpen(true)
        }}
      >
        {t('unlink.action')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        tone="destructive"
        title={t('unlink.title', { provider: label })}
        description={t('unlink.description', { provider: label })}
        confirmLabel={t('unlink.confirm')}
        pendingLabel={t('unlink.pending')}
        pending={unlink.isPending}
        onConfirm={() => {
          if (lastWayIn) return
          if (proof === 'step_up') {
            close()
            setProving(true)
            return
          }
          run()
        }}
      >
        {lastWayIn ? (
          <Alert>
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertTitle>
              {t(ssoOnly ? 'unlink.ssoTitle' : 'unlink.lastMethodTitle')}
            </AlertTitle>
            <AlertDescription className="space-y-3">
              <p>
                {t(
                  ssoOnly
                    ? 'unlink.ssoDescription'
                    : 'unlink.lastMethodDescription',
                  { provider: label },
                )}
              </p>
              {ssoOnly ? null : (
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    size="sm"
                    onClick={() => jumpTo(ACCOUNT_PASSWORD_ANCHOR, close)}
                  >
                    {t('unlink.setPassword')}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => jumpTo(ACCOUNT_PASSKEYS_ANCHOR, close)}
                  >
                    {t('unlink.addPasskey')}
                  </Button>
                </div>
              )}
            </AlertDescription>
          </Alert>
        ) : null}
      </ConfirmDialog>
      <StepUpDialog
        scope={proving ? LINKED_ACCOUNTS_STEP_UP : null}
        description={t('linked.stepUpUnlink', { provider: label })}
        onVerified={() => {
          setProving(false)
          run()
        }}
        onCancel={() => setProving(false)}
      />
    </>
  )
}
