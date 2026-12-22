import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CirclePlusGlassIcon, RouteGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  isTunnelsUnavailable,
  useTunnelRun,
  useTunnels,
  type Tunnel,
  type TunnelRun,
} from '../../../queries/cloudflareTunnels'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import type { CloudflareTabProps } from '../tabRegistry'
import { CreateSheet } from '../tunnels/CreateSheet'
import { DeleteTunnelSheet } from '../tunnels/DeleteTunnelSheet'
import { HostnamesSheet } from '../tunnels/HostnamesSheet'
import { RunSheet } from '../tunnels/RunSheet'
import { TunnelCard } from '../tunnels/TunnelCard'

type Modal =
  | { kind: 'none' }
  | { kind: 'create' }
  | { kind: 'run'; tunnel: Tunnel; run: TunnelRun }
  | { kind: 'hostnames'; tunnel: Tunnel }
  | { kind: 'delete'; tunnel: Tunnel }

export default function TunnelsTab({
  canWrite,
  onSelectTab,
  focus,
}: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const tunnels = useTunnels()
  const zones = useCloudflareZones(true)
  const runMut = useTunnelRun()
  const [modal, setModal] = useState<Modal>({ kind: 'none' })
  const stepUp = useHubStepUp('cloudflare', (e) =>
    toast.add({ type: 'error', title: hubStepUpMessage(e, t) }),
  )
  const close = () => setModal({ kind: 'none' })
  if (tunnels.isPending) return <TableSkeleton columnCount={3} />
  if (tunnels.isError) {
    if (isTunnelsUnavailable(tunnels.error)) return null
    return (
      <EmptyState
        icon={<RouteGlassIcon className="size-6" />}
        kind="error"
        title={t('tunnels.loadError')}
        description={tunnels.error.message}
      />
    )
  }
  // A deep link lists its tunnel first.
  const list = [...tunnels.data.tunnels].sort(
    (a, b) => Number(b.id === focus?.id) - Number(a.id === focus?.id),
  )
  const zoneName = zones.data?.zones[0]?.name ?? ''
  const showRun = (tunnel: Tunnel) =>
    void stepUp.run(async () => {
      const res = await runMut.mutateAsync({ id: tunnel.id })
      setModal({ kind: 'run', tunnel, run: res.run })
    })
  return (
    <div className="grid gap-3">
      <div className="flex items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          {t('tunnels.summary', { count: list.length })}
        </p>
        <Button
          type="button"
          size="sm"
          disabled={!canWrite}
          onClick={() => setModal({ kind: 'create' })}
        >
          <CirclePlusGlassIcon />
          {t('tunnels.add')}
        </Button>
      </div>
      {list.length === 0 ? (
        <EmptyState
          icon={<RouteGlassIcon className="size-6" />}
          title={t('tunnels.empty')}
          description={t('tunnels.emptyBody')}
        />
      ) : (
        <ul className="grid gap-2" aria-label={t('tabs.tunnels')}>
          {list.map((tn) => (
            <TunnelCard
              key={tn.id}
              tunnel={tn}
              canWrite={canWrite}
              onHostnames={() => setModal({ kind: 'hostnames', tunnel: tn })}
              onRun={() => showRun(tn)}
              onDelete={() => setModal({ kind: 'delete', tunnel: tn })}
            />
          ))}
        </ul>
      )}
      {modal.kind === 'create' ? (
        <CreateSheet
          onClose={close}
          onCreated={(tunnel, run) => setModal({ kind: 'run', tunnel, run })}
        />
      ) : null}
      {modal.kind === 'run' ? (
        <RunSheet
          id={modal.tunnel.id}
          name={modal.tunnel.name}
          run={modal.run}
          onClose={close}
        />
      ) : null}
      {modal.kind === 'hostnames' ? (
        <HostnamesSheet
          tunnel={modal.tunnel}
          zoneName={zoneName}
          onClose={close}
          onOpenDns={(focus) => {
            close()
            onSelectTab?.('dns', focus)
          }}
        />
      ) : null}
      {modal.kind === 'delete' ? (
        <DeleteTunnelSheet tunnel={modal.tunnel} onClose={close} />
      ) : null}
      {stepUp.dialog}
    </div>
  )
}

// ref: b6c8b1e734bb
