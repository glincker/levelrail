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
import {
  AWS_KINDS,
  useAwsStatus,
  useDisconnectAws,
  useRecheckAws,
  type AwsKind,
} from '@/queries/awsHub'
import { useGrantsMe } from '@/queries/cloudflareGrants'
import { useAwsT } from './awsFormat'
import { ConnectCard } from './ConnectCard'
import { InventoryTable } from './InventoryTable'

// Brand name, not translated.
const BRAND = 'AWS'

export function AwsHubPage() {
  const t = useAwsT()
  const isRoot = useGrantsMe().data?.root === true
  const status = useAwsStatus()
  const recheck = useRecheckAws()
  const disconnect = useDisconnectAws()
  const [kind, setKind] = useState<AwsKind>('instances')
  const [confirming, setConfirming] = useState(false)
  const data = status.data
  const unavailable =
    status.error instanceof ApiError && status.error.status === 501
  const check = data?.check
  const kinds = AWS_KINDS.filter((k) => !check?.missing_kinds.includes(k))
  const icon = <ServerGlassIcon className="size-6" />

  return (
    <PageTemplate
      logo={<BrandTile name="aws" label={BRAND} size="lg" labelled />}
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
          {data.region ? (
            <p className="text-xs text-muted-foreground">
              {t('region', { region: data.region })}
            </p>
          ) : null}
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
          <Tabs value={kind} onValueChange={(v) => setKind(v as AwsKind)}>
            <TabsList aria-label={t('kinds')}>
              {kinds.map((k) => (
                <TabsTrigger key={k} value={k}>
                  {t(`kind.${k}`)}
                  {check?.counts?.[k] !== undefined
                    ? ` (${check.counts[k]})`
                    : ''}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          <InventoryTable key={kind} kind={kind} />
        </div>
      )}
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

// ref: 65b8a8a30a04
