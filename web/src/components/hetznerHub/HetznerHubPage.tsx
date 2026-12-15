import { useState } from 'react'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { BrandTile } from '@/components/BrandLogoBadge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { ApiError } from '@/lib/apiError'
import { formatRelativeTime } from '@/lib/relativeTime'
import { useGrantsMe } from '@/queries/cloudflareGrants'
import {
  HETZNER_KINDS,
  useDisconnectHetzner,
  useHetznerStatus,
  useRecheckHetzner,
  type HetznerItem,
  type HetznerKind,
} from '@/queries/hetznerHub'
import { useHetznerT } from './hetznerFormat'
import { ConnectCard } from './ConnectCard'
import { FirewallSheet } from './FirewallSheet'
import { InventoryTable } from './InventoryTable'
import { ServerSheet } from './ServerSheet'

// Brand name, not translated.
const BRAND = 'Hetzner'

export function HetznerHubPage() {
  const t = useHetznerT()
  const isRoot = useGrantsMe().data?.root === true
  const status = useHetznerStatus()
  const recheck = useRecheckHetzner()
  const disconnect = useDisconnectHetzner()
  const [kind, setKind] = useState<HetznerKind>('servers')
  const [open, setOpen] = useState<HetznerItem | null>(null)
  const [confirming, setConfirming] = useState(false)
  const data = status.data
  const unavailable =
    status.error instanceof ApiError && status.error.status === 501
  const check = data?.check
  const kinds = HETZNER_KINDS.filter((k) => !check?.missing_kinds.includes(k))
  const icon = <ServerGlassIcon className="size-6" />

  return (
    <PageTemplate
      logo={<BrandTile name="hetzner" label={BRAND} size="lg" labelled />}
      title={t('title')}
      description={data?.connected ? undefined : t('description')}
      status={
        data?.connected && check ? (
          <Badge
            variant={
              !check.valid
                ? 'destructive'
                : check.status === 'limited'
                  ? 'warning'
                  : 'success'
            }
          >
            {t(`status.${check.valid ? check.status : 'invalid'}`)}
          </Badge>
        ) : data ? (
          <Badge variant="muted">{t('status.notConnected')}</Badge>
        ) : undefined
      }
      actions={
        data?.connected ? (
          <div className="flex items-center gap-2">
            {check?.checked_at ? (
              <span className="text-xs text-muted-foreground">
                {t('checked', { when: formatRelativeTime(check.checked_at) })}
              </span>
            ) : null}
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!isRoot || recheck.isPending}
              onClick={() => recheck.mutate()}
            >
              {recheck.isPending ? t('rechecking') : t('recheck')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={!isRoot}
              onClick={() => setConfirming(true)}
            >
              {t('disconnect.action')}
            </Button>
          </div>
        ) : undefined
      }
      width="wide"
    >
      {!isRoot ? (
        <Badge variant="muted" className="w-fit">
          {t('rootOnly')}
        </Badge>
      ) : null}
      {status.isPending ? (
        <TableSkeleton columnCount={3} />
      ) : unavailable ? (
        <EmptyState
          icon={icon}
          title={t('unavailableTitle')}
          description={t('unavailableBody')}
        />
      ) : status.isError ? (
        <EmptyState
          kind="error"
          icon={icon}
          title={t('error')}
          description={status.error.message}
        />
      ) : !data?.connected ? (
        <ConnectCard
          help={data?.help ?? { token_url: '', scope: '' }}
          canWrite={isRoot}
        />
      ) : (
        <div className="grid gap-3">
          {check?.status === 'limited' ? (
            <p role="status" className="text-xs text-muted-foreground">
              {t('limited', { kinds: check.missing_kinds.join(', ') })}
            </p>
          ) : null}
          {recheck.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {recheck.error.message}
            </p>
          ) : null}
          <Tabs value={kind} onValueChange={(v) => setKind(v as HetznerKind)}>
            <TabsList aria-label={t('kinds')}>
              {kinds.map((k) => (
                <TabsTrigger key={k} value={k}>
                  {t(`kind.${k}`)}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          <InventoryTable key={kind} kind={kind} onOpen={setOpen} />
        </div>
      )}
      {open?.kind === 'servers' ? (
        <ServerSheet item={open} onClose={() => setOpen(null)} />
      ) : null}
      {open?.kind === 'firewalls' ? (
        <FirewallSheet item={open} onClose={() => setOpen(null)} />
      ) : null}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('disconnect.title')}
        description={t('disconnect.body')}
        confirmLabel={t('disconnect.confirm')}
        tone="destructive"
        pending={disconnect.isPending}
        error={disconnect.error?.message}
        onConfirm={() =>
          disconnect.mutate(undefined, {
            onSuccess: () => setConfirming(false),
          })
        }
      />
    </PageTemplate>
  )
}

// ref: 58a0a9e928f1
