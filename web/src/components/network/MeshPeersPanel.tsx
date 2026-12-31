import {
  RestoreGlassIcon,
  WifiHighGlassIcon,
  WifiOffGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { CopyButton } from '@/components/ui/copy-button'
import { useMeshStatus } from '../../queries/mesh'
import { ApiError } from '../../lib/apiError'
import { LoadError } from '../LoadError'
import type { MeshPeerResource } from '../../types/mesh'
import { DeleteNodeDialog } from '../DeleteNodeDialog'
import { RejoinMeshButton } from '../RejoinMeshButton'
import { RotateMeshKeyDialog } from '../RotateMeshKeyDialog'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'

// One row's worth of columns, actions in their own trailing column (not
// folded into the health cell like NodeMeshCard's own PeerRow): this
// panel is the fleet-wide action surface the per-node mesh card doesn't
// need to be, since a node detail page already has the node's own
// cordon/drain/delete controls elsewhere on that page.
const MESH_PEER_GRID =
  'grid grid-cols-[minmax(0,1.2fr)_minmax(0,0.9fr)_minmax(0,1.2fr)_auto] items-center gap-3'

function formatHandshake(never: string, iso?: string): string {
  if (!iso) {
    return never
  }
  return formatDateTime(new Date(iso))
}

function PeerActionsRow({
  peer,
  isLocal,
}: {
  peer: MeshPeerResource
  isLocal: boolean
}) {
  const name = peer.name || peer.node_id
  return (
    <div className="flex flex-wrap items-center justify-end gap-1.5">
      <RejoinMeshButton nodeId={peer.node_id} nodeName={name} />
      <RotateMeshKeyDialog nodeId={peer.node_id} nodeName={name} />
      {isLocal ? null : <DeleteNodeDialog id={peer.node_id} name={name} />}
    </div>
  )
}

function PeerRow({
  peer,
  isLocal,
}: {
  peer: MeshPeerResource
  isLocal: boolean
}) {
  const { t } = useTranslation('statePlaceholders')
  const label = peer.name || peer.node_id
  return (
    <div
      className={`${MESH_PEER_GRID} border-b border-border px-3 py-2 text-sm last:border-b-0`}
    >
      <div className="min-w-0">
        <div className="truncate font-medium text-foreground">
          {label}
          {isLocal ? (
            <span className="ml-1.5 text-xs text-muted-foreground">
              {t('mesh.thisControlPlane')}
            </span>
          ) : null}
        </div>
        <div className="flex min-w-0 items-center gap-1">
          <TruncatedText
            as="div"
            text={peer.mesh_address || t('mesh.noAddress')}
            className="truncate font-mono text-xs text-muted-foreground"
          />
          {peer.mesh_address ? (
            <CopyButton
              value={peer.mesh_address}
              variant="ghost"
              aria-label={t('mesh.copyAddress', { name: label })}
            />
          ) : null}
        </div>
      </div>
      <div>
        {!peer.live ? (
          <Badge variant="muted">
            <RestoreGlassIcon className="size-4.5" aria-hidden="true" />
            {t('mesh.notPeered')}
          </Badge>
        ) : peer.healthy ? (
          <Badge variant="success">
            <WifiHighGlassIcon className="size-4.5" aria-hidden="true" />
            {t('mesh.healthy')}
          </Badge>
        ) : (
          <Badge variant="destructive">
            <WifiOffGlassIcon className="size-4.5" aria-hidden="true" />
            {t('mesh.stale')}
          </Badge>
        )}
        {peer.live && peer.healthy ? null : (
          <p className="mt-1 text-xs text-muted-foreground">
            {t(peer.live ? 'mesh.staleHint' : 'mesh.notPeeredHint')}
          </p>
        )}
      </div>
      <TruncatedText
        as="div"
        text={
          peer.live
            ? formatHandshake(t('mesh.never'), peer.last_handshake_at)
            : t('mesh.noEntry')
        }
        className="truncate text-xs text-muted-foreground"
      />
      <PeerActionsRow peer={peer} isLocal={isLocal} />
    </div>
  )
}

// The network topology page's own action surface: every node on the
// mesh, its live connection health, and the three operator actions this
// page was missing entirely (rotate key, force a resync, remove the
// node). GET /api/v1/mesh degrading to a 501 (mesh networking disabled)
// is handled one level up, by NetworkPage's own banner off
// topology.mesh_enabled, so this panel renders nothing for that case
// rather than duplicating the message.
export function MeshPeersPanel({ localNodeId }: { localNodeId?: string }) {
  const { t } = useTranslation('statePlaceholders')
  const { data, isPending, error, refetch } = useMeshStatus()

  if (isPending) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t('mesh.peers')}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-2">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </CardContent>
      </Card>
    )
  }

  if (
    error &&
    !data &&
    !(error instanceof ApiError && [401, 403, 501].includes(error.status))
  ) {
    return (
      <LoadError
        title={t('mesh.peers')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }

  if (!data) {
    return null
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('mesh.peers')}</CardTitle>
      </CardHeader>
      <CardContent>
        {data.peers.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('mesh.noPeers')}</p>
        ) : (
          <div className="overflow-hidden rounded-lg border border-border">
            <div
              className={`${MESH_PEER_GRID} border-b border-border bg-muted/40 px-3 py-2 text-xs font-medium text-muted-foreground`}
            >
              <span>{t('mesh.peer')}</span>
              <span>{t('mesh.health')}</span>
              <span>{t('mesh.lastHandshake')}</span>
              <span className="text-right">{t('mesh.actions')}</span>
            </div>
            {data.peers.map((peer) => (
              <PeerRow
                key={peer.node_id || peer.public_key}
                peer={peer}
                isLocal={
                  peer.node_id !== '' &&
                  peer.node_id === (localNodeId ?? data.local_node_id)
                }
              />
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  )
}
