import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import { fetchMyCredentials } from '../queries/myCredentials'
import type { TokenResource } from '../types/token'
import { LiveTokensStep } from './account/LiveTokensStep'
import { PasswordFields } from './account/PasswordFields'
import { usePasswordForm } from './account/usePasswordForm'
import { useSession } from '../queries/security'
import { Button } from './ui/button'
import { ModalFooter, ModalShell } from './ui/modal-shell'
import { toast } from './ui/toast'
import { SecurityRow } from './account/AccountCardStates'

// The server collapses "no session" and "wrong current password" into one
// 401 on purpose, so the form surfaces its message as-is.
export function PasswordRow({ id }: { id: string }) {
  const { t } = useTranslation('settings')
  const { data: session } = useSession()
  const [open, setOpen] = useState(false)
  const title = session.has_password
    ? t('accountPage.password.titleChange')
    : t('accountPage.password.titleSet')
  return (
    <SecurityRow
      id={id}
      icon={<LockGlassIcon />}
      title={t('accountPage.signIn.password')}
      on={session.has_password}
      badge={
        session.has_password
          ? t('accountPage.signIn.set')
          : t('accountPage.signIn.notSet')
      }
      actions={
        <Button
          type="button"
          size="sm"
          variant={session.has_password ? 'outline' : 'tinted'}
          aria-label={title}
          onClick={() => setOpen(true)}
        >
          {session.has_password
            ? t('accountPage.signIn.change')
            : t('accountPage.signIn.setAction')}
        </Button>
      }
    >
      {open ? (
        <PasswordModal title={title} onClose={() => setOpen(false)} />
      ) : null}
    </SecurityRow>
  )
}

function PasswordModal({
  title,
  onClose,
}: {
  title: string
  onClose: () => void
}) {
  const { t } = useTranslation('settings')
  const formId = useId()
  const { data: session } = useSession()
  const [liveTokens, setLiveTokens] = useState<TokenResource[] | null>(null)

  async function showLiveTokens() {
    const mine = await fetchMyCredentials().catch(() => null)
    const now = Date.now()
    const live = (mine?.tokens ?? []).filter(
      (token) =>
        !token.revoked_at &&
        (!token.expires_at || Date.parse(token.expires_at) > now),
    )
    if (live.length > 0) setLiveTokens(live)
    else onClose()
  }

  const form = usePasswordForm(session.has_password, () => {
    toast.add({
      title: t('accountPage.password.changed'),
      description: t('accountPage.password.changedBody'),
      type: 'success',
    })
    void showLiveTokens()
  })

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="sm"
      title={title}
      subtitle={
        session.has_password
          ? t('accountPage.password.descChange')
          : t('accountPage.password.descSet')
      }
    >
      {liveTokens ? (
        <LiveTokensStep tokens={liveTokens} onDone={onClose} />
      ) : null}
      <form
        hidden={liveTokens !== null}
        id={formId}
        onSubmit={form.onSubmit}
        className="space-y-4"
      >
        <PasswordFields state={form} hasPassword={session.has_password} />
      </form>
      {liveTokens ? null : (
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('accountPage.twoFactor.cancel')}
          </Button>
          <Button type="submit" form={formId} disabled={form.pending}>
            {form.pending
              ? t('accountPage.password.saving')
              : session.has_password
                ? t('accountPage.password.submitChange')
                : t('accountPage.password.submitSet')}
          </Button>
        </ModalFooter>
      )}
    </ModalShell>
  )
}
