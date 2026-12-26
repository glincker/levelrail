import { Suspense, lazy, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { formatCores, formatSize } from '../../lib/format'
import { reserveLimit, reservePlan, type NodeRoom } from '../../lib/reserveRoom'
import {
  useReleaseNodeReservation,
  type NodeReservation,
  type NodeReservations as Reservations,
} from '../../queries/nodeReservations'
import { userListQueryOptions } from '../../queries/users'

const ReserveRoomDialog = lazy(() =>
  import('./ReserveRoomDialog').then((m) => ({ default: m.ReserveRoomDialog })),
)

const cores = (milli: number) => formatCores(milli / 1000)

function ReleaseDialog({
  nodeId,
  data,
  room,
  entry,
  onClose,
}: Readonly<{
  nodeId: string
  data: Reservations
  room: NodeRoom
  entry: NodeReservation
  onClose: () => void
}>) {
  const { t } = useTranslation(['nodes', 'nodeReserve'])
  const release = useReleaseNodeReservation(nodeId)
  const { after } = reservePlan(data, room, entry.purpose, {
    cpu: 0,
    memory: 0,
  })
  const consequences = [t('nodeReserve:releaseSafe')]
  if (room.free && after) {
    consequences.push(
      t('nodeReserve:releaseEffect', {
        cpuBefore: cores(room.free.cpu),
        cpuAfter: cores(after.cpu),
        memoryBefore: formatSize(room.free.memory),
        memoryAfter: formatSize(after.memory),
      }),
    )
  }
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      title={t('nodeReserve:releaseTitle', { purpose: entry.purpose })}
      consequences={consequences}
      confirmLabel={t('nodeReserve:release')}
      pendingLabel={t('nodeReserve:releasing')}
      pending={release.isPending}
      error={release.error?.message}
      onConfirm={() => {
        release.mutate(entry.purpose, {
          onSuccess: () => {
            toast.add({
              title: t('nodeReserve:released', { purpose: entry.purpose }),
              type: 'success',
            })
            onClose()
          },
        })
      }}
    />
  )
}

type Open =
  | { kind: 'edit'; entry: NodeReservation | null }
  | { kind: 'release'; entry: NodeReservation }

// Rendered only for callers who may write reservations, since every route is root only.
export function NodeReservations({
  nodeId,
  data,
  room,
}: Readonly<{ nodeId: string; data: Reservations; room: NodeRoom }>) {
  const { t } = useTranslation(['nodes', 'nodeReserve'])
  const users = useQuery(userListQueryOptions())
  const [open, setOpen] = useState<Open | null>(null)
  const close = () => setOpen(null)
  const limit = room.capacity
    ? reserveLimit(room.capacity, data.max_percent)
    : null

  const setBy = (r: NodeReservation) => {
    if (!r.updated_by) return ''
    const user = users.data?.find((u) => u.id === r.updated_by)
    return t('nodeReserve:setBy', {
      who: user?.email ?? r.updated_by,
      when: formatDateTime(r.updated_at),
    })
  }

  return (
    <section
      aria-labelledby="node-reserved-room"
      className="space-y-3 border-t pt-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 id="node-reserved-room" className="text-sm font-medium">
            {t('nodeReserve:title')}
          </h3>
          <p className="text-xs text-muted-foreground tabular-nums">
            {limit
              ? t('nodeReserve:total', {
                  cpu: cores(data.cpu_milli_reserved),
                  cpuMax: cores(limit.cpu),
                  memory: formatSize(data.memory_bytes_reserved),
                  memoryMax: formatSize(limit.memory),
                  percent: data.max_percent,
                })
              : t('nodeReserve:unknownSize')}
          </p>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          writeAction
          onClick={() => setOpen({ kind: 'edit', entry: null })}
        >
          <PlusGlassIcon size="1.2em" aria-hidden="true" />
          {t('nodeReserve:add')}
        </Button>
      </div>

      {data.reservations.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('nodeReserve:empty')}
        </p>
      ) : (
        <ul className="max-h-80 divide-y overflow-y-auto rounded-lg border">
          {data.reservations.map((r) => (
            <li
              key={r.purpose}
              className="flex flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2"
            >
              <div className="min-w-0 flex-1">
                <TruncatedText
                  text={r.purpose}
                  className="block text-sm font-medium"
                />
                <TruncatedText
                  text={setBy(r)}
                  className="block text-xs text-muted-foreground"
                />
              </div>
              <span className="text-sm tabular-nums">
                {t('nodeReserve:amounts', {
                  cpu: cores(r.cpu_milli),
                  memory: formatSize(r.memory_bytes),
                })}
              </span>
              <div className="flex gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  writeAction
                  aria-label={t('nodeReserve:changeLabel', {
                    purpose: r.purpose,
                  })}
                  onClick={() => setOpen({ kind: 'edit', entry: r })}
                >
                  {t('nodeReserve:change')}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  writeAction
                  aria-label={t('nodeReserve:releaseLabel', {
                    purpose: r.purpose,
                  })}
                  onClick={() => setOpen({ kind: 'release', entry: r })}
                >
                  {t('nodeReserve:release')}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {open?.kind === 'edit' ? (
        <Suspense fallback={null}>
          <ReserveRoomDialog
            nodeId={nodeId}
            data={data}
            room={room}
            entry={open.entry}
            onClose={close}
          />
        </Suspense>
      ) : null}
      {open?.kind === 'release' ? (
        <ReleaseDialog
          nodeId={nodeId}
          data={data}
          room={room}
          entry={open.entry}
          onClose={close}
        />
      ) : null}
    </section>
  )
}

// ref: 85db27c19a7b
