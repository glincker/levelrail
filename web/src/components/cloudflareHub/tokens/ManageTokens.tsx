import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '@/lib/formatDate'
import { isCfUnavailable } from '../../../queries/cloudflareApi'
import type { CloudflarePermission } from '../../../queries/cloudflareHub'
import {
  useCfTokens,
  type ManagedToken,
} from '../../../queries/cloudflareTokens'
import { CreateTokenSheet } from './CreateTokenSheet'
import { DeleteTokenSheet } from './DeleteTokenSheet'

function TokenRow({
  token,
  isHub,
  onDelete,
}: Readonly<{ token: ManagedToken; isHub: boolean; onDelete: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const reasonId = `cf-token-reason-${token.id}`
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg bg-muted/40 px-3 py-2 text-sm">
      <span className="min-w-32 flex-1 font-medium">{token.name}</span>
      {isHub ? <Badge variant="info">{t('tokens.hubBadge')}</Badge> : null}
      {token.issued_by_levelrail ? (
        <Badge variant="muted">{t('tokens.issued')}</Badge>
      ) : null}
      <Badge variant={token.status === 'active' ? 'success' : 'muted'}>
        {token.status}
      </Badge>
      <span className="text-xs text-muted-foreground">
        {token.expires_at ? formatDateTime(token.expires_at) : t('noExpiry')}
      </span>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={isHub}
        aria-describedby={isHub ? reasonId : undefined}
        onClick={onDelete}
      >
        {t('tokens.delete')}
      </Button>
      {isHub ? (
        <span id={reasonId} className="w-full text-xs text-muted-foreground">
          {t('tokens.hubDeleteReason')}
        </span>
      ) : null}
    </li>
  )
}

export default function ManageTokens({
  perms,
  accountId,
}: Readonly<{ perms: CloudflarePermission[]; accountId: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const list = useCfTokens(true)
  const [creating, setCreating] = useState(false)
  const [deleting, setDeleting] = useState<ManagedToken | null>(null)
  if (list.isError && isCfUnavailable(list.error)) return null
  const hub = list.data?.hub_token
  const rows: ManagedToken[] = hub
    ? [
        {
          id: hub.id,
          name: hub.name,
          status: hub.status,
          expires_at: hub.expires_at,
          issued_by_levelrail: false,
        },
        ...(list.data?.tokens ?? []).filter((x) => x.id !== hub.id),
      ]
    : []
  return (
    <section aria-labelledby="cf-manage-tokens" className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="cf-manage-tokens" className="text-sm font-medium">
          {t('tokens.title')}
        </h3>
        <Button type="button" size="sm" onClick={() => setCreating(true)}>
          {t('tokens.new')}
        </Button>
      </div>
      {list.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('tokens.loadError')}
        </p>
      ) : null}
      {hub?.last_used_at ? (
        <p className="text-xs text-muted-foreground">
          {t('tokens.lastUsed', { when: formatDateTime(hub.last_used_at) })}
        </p>
      ) : null}
      {rows.length > 0 ? (
        <ul aria-label={t('tokens.title')} className="grid gap-1.5">
          {rows.map((r) => (
            <TokenRow
              key={r.id}
              token={r}
              isHub={r.id === hub?.id}
              onDelete={() => setDeleting(r)}
            />
          ))}
        </ul>
      ) : null}
      {creating ? (
        <CreateTokenSheet
          perms={perms}
          accountId={accountId}
          onClose={() => setCreating(false)}
        />
      ) : null}
      {deleting ? (
        <DeleteTokenSheet token={deleting} onClose={() => setDeleting(null)} />
      ) : null}
    </section>
  )
}

// ref: ee942211cf34
