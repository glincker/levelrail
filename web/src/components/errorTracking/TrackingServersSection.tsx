import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BugGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CardSkeleton } from '@/components/ui/card-skeleton'
import { EmptyState } from '@/components/ui/empty-state'
import { StatusBadge } from '@/components/ui/status-badge'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { logoIdForIntegration } from '../../lib/brandLogos'
import {
  useDisconnectTracking,
  useRecheckTracking,
  useTrackingConnections,
} from '../../queries/trackingServers'
import type {
  TrackingConnection,
  TrackingSuggestion,
} from '../../types/trackingServers'
import { BrandLogoBadge } from '../BrandLogoBadge'
import { DisconnectConnectionDialog } from '../ConnectionCard'
import { ConnectTrackingDialog } from './ConnectTrackingDialog'

function ServerRow({ conn }: { conn: TrackingConnection }) {
  const { t } = useTranslation('errorTracking')
  const recheck = useRecheckTracking()
  const disconnect = useDisconnectTracking()
  const [open, setOpen] = useState(false)
  const apps = conn.apps ?? []
  const failed = (error: Error) => {
    toast.add({ title: error.message, type: 'error' })
  }

  return (
    <li className="flex flex-wrap items-center gap-3 py-2.5 first:pt-0 last:pb-0">
      <BrandLogoBadge
        logoId={logoIdForIntegration(conn.provider)}
        className="size-6"
        fallback={<BugGlassIcon className="size-5" aria-hidden="true" />}
      />
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium text-foreground">
          {conn.name}
          <StatusBadge
            tone={conn.last_error ? 'danger' : 'success'}
            label={t(conn.last_error ? 'servers.failing' : 'servers.working')}
          />
          {conn.shared ? (
            <StatusBadge tone="neutral" label={t('servers.shared')} />
          ) : null}
        </p>
        <p className="text-xs break-words text-muted-foreground">
          {conn.last_error ?? conn.base_url}
        </p>
        <p className="text-xs break-words text-muted-foreground">
          {apps.length > 0
            ? t('servers.usedBy', { apps: apps.join(', ') })
            : t('servers.unused')}
        </p>
      </div>
      <Button
        variant="outline"
        size="sm"
        disabled={recheck.isPending}
        onClick={() => {
          recheck.mutate(conn.id, { onError: failed })
        }}
      >
        {recheck.isPending ? t('servers.checking') : t('servers.recheck')}
      </Button>
      {apps.length === 0 ? (
        <DisconnectConnectionDialog
          open={open}
          onOpenChange={setOpen}
          title={t('servers.disconnectTitle', { name: conn.name })}
          description={t('servers.disconnectBody')}
          pending={disconnect.isPending}
          actionLabel={t('servers.disconnect')}
          pendingLabel={t('servers.disconnecting')}
          onConfirm={() => {
            disconnect.mutate(conn.id, { onError: failed })
          }}
        />
      ) : null}
    </li>
  )
}

/** TrackingServersSection manages the shared sign-ins; the server allows root only. */
export function TrackingServersSection() {
  const { t } = useTranslation('errorTracking')
  const { can } = useAbilities()
  const allowed = can('root')
  const query = useTrackingConnections(allowed)
  const [dialog, setDialog] = useState<{
    suggestion?: TrackingSuggestion
  } | null>(null)
  if (!allowed) return null

  const connections = query.data?.connections ?? []
  const suggestions = query.data?.suggestions ?? []
  const connectButton = (
    <Button
      size="sm"
      disabled={!query.data}
      onClick={() => {
        setDialog({})
      }}
    >
      <PlusGlassIcon className="size-4" aria-hidden="true" />
      {t('servers.connect')}
    </Button>
  )

  return (
    <section aria-labelledby="integrations-tracking" className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2
            id="integrations-tracking"
            className="font-(family-name:--glinr-font-display) text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground"
          >
            {t('servers.title')}
          </h2>
          <p className="text-sm text-muted-foreground">
            {t('servers.description')}
          </p>
        </div>
        {connections.length > 0 ? connectButton : null}
      </div>
      {suggestions.map((s) => (
        <div
          key={`${s.provider}:${s.app}`}
          className="flex flex-wrap items-center gap-3 rounded-lg border border-border px-3 py-2 text-sm"
        >
          <span className="min-w-0 flex-1 break-words">
            {t('servers.suggestion', { app: s.app, url: s.base_url })}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setDialog({ suggestion: s })
            }}
          >
            {t('servers.connectThis')}
          </Button>
        </div>
      ))}
      {query.isPending ? (
        <CardSkeleton titleWidth="w-32" rows={2} />
      ) : query.isError ? (
        <EmptyState
          kind="error"
          icon={<BugGlassIcon className="size-6" />}
          title={t('loadFailed')}
          description={query.error.message}
          action={
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                void query.refetch()
              }}
            >
              {t('retry')}
            </Button>
          }
        />
      ) : connections.length === 0 ? (
        <EmptyState
          icon={<BugGlassIcon className="size-6" />}
          title={t('servers.emptyTitle')}
          description={t('servers.emptyBody')}
          action={connectButton}
        />
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border px-3 py-2.5">
          {connections.map((c) => (
            <ServerRow key={c.id} conn={c} />
          ))}
        </ul>
      )}
      {dialog ? (
        <ConnectTrackingDialog
          providers={query.data?.providers ?? []}
          suggestion={dialog.suggestion}
          onClose={() => {
            setDialog(null)
          }}
        />
      ) : null}
    </section>
  )
}

// ref: 1763756aa006
