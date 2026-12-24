import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { BrandTile } from '@/components/BrandLogoBadge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { createTokenUrl } from '@/lib/cloudflareHub'
import {
  useAddCloudflareAccount,
  useRemoveCloudflareAccount,
  useRenameCloudflareAccount,
  type CloudflareAccount,
} from '@/queries/cloudflareAccounts'

// A product name, not translatable copy.
const BRAND = 'Cloudflare'

export type AccountAction =
  { kind: 'add' } | { kind: 'rename' | 'remove'; account: CloudflareAccount }

const FIELD = 'grid gap-1 text-xs text-muted-foreground'

// Matches the server's account name limit.
const NAME_MAX = 64

function AccountForm({
  account,
  tokenUrl,
  onClose,
}: Readonly<{
  account?: CloudflareAccount
  tokenUrl?: string
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const add = useAddCloudflareAccount()
  const rename = useRenameCloudflareAccount()
  const [name, setName] = useState(account?.name ?? '')
  const [token, setToken] = useState('')
  const pending = add.isPending || rename.isPending
  const error = add.error ?? rename.error
  const ready = account ? name.trim() !== '' : token.trim() !== ''

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready || pending) return
    const done = { onSuccess: onClose }
    if (account) rename.mutate({ id: account.id, name: name.trim() }, done)
    else add.mutate({ name: name.trim(), token: token.trim() }, done)
  }

  return (
    <form onSubmit={submit} className="grid gap-3">
      <label className={FIELD}>
        {t('accounts.nameLabel')}
        <Input
          value={name}
          maxLength={NAME_MAX}
          autoComplete="off"
          placeholder={account ? undefined : t('accounts.nameOptional')}
          onChange={(e) => setName(e.target.value)}
        />
      </label>
      {account ? null : (
        <>
          <label className={FIELD}>
            {t('tokenLabel')}
            <Input
              type="password"
              autoComplete="off"
              spellCheck={false}
              value={token}
              placeholder={t('tokenPlaceholder')}
              onChange={(e) => setToken(e.target.value)}
            />
          </label>
          <p className="text-xs text-muted-foreground">
            {t('createHint')}{' '}
            <a
              href={createTokenUrl(tokenUrl)}
              target="_blank"
              rel="noreferrer noopener"
              className="underline underline-offset-2"
            >
              {t('createLink')}
            </a>
          </p>
        </>
      )}
      {error ? (
        <p role="alert" className="text-xs text-destructive">
          {error.message}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('cancel')}
        </Button>
        <Button type="submit" disabled={!ready || pending}>
          {account
            ? t(pending ? 'accounts.saving' : 'accounts.save')
            : t(pending ? 'connecting' : 'accounts.add')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export default function AccountDialogs({
  action,
  tokenUrl,
  onClose,
}: Readonly<{
  action: AccountAction
  tokenUrl?: string
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const remove = useRemoveCloudflareAccount()

  if (action.kind === 'remove') {
    const { account } = action
    return (
      <ConfirmDialog
        open
        onOpenChange={(open) => {
          if (!open) onClose()
        }}
        title={t('accounts.removeTitle', { name: account.name })}
        consequences={[t('accounts.removeConsequence')]}
        confirmLabel={t('accounts.remove')}
        tone="destructive"
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => remove.mutate(account.id, { onSuccess: onClose })}
      />
    )
  }
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      keepOpenOnOutsidePress
      focusBody
      logo={<BrandTile name="cloudflare" label={BRAND} size="md" />}
      title={t(
        action.kind === 'add' ? 'accounts.addTitle' : 'accounts.renameTitle',
      )}
      subtitle={
        action.kind === 'add' ? t('accounts.addSubtitle') : action.account.name
      }
    >
      <AccountForm
        account={action.kind === 'rename' ? action.account : undefined}
        tokenUrl={tokenUrl}
        onClose={onClose}
      />
    </ModalShell>
  )
}

// ref: a70b75f43736
