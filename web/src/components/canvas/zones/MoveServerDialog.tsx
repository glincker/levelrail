import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  movePreviewQueryOptions,
  useStartNodeMove,
} from '../../../queries/nodeMoves'
import { MovePreviewFacts } from './MovePreviewFacts'
import type { ZoneServer, ZoneWorkload } from './zoneModel'

// Confirms a move against the server's dry run; progress is shown on the card.
export function MoveServerDialog({
  workload,
  servers,
  targetId,
  onStarted,
  onClose,
}: {
  workload: ZoneWorkload
  servers: ZoneServer[]
  targetId?: string
  onStarted: (moveId: string) => void
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const { t: tm } = useTranslation('nodeMove')
  const source = servers.find((s) =>
    s.workloads.some(
      (w) => w.kind === workload.kind && w.name === workload.name,
    ),
  )
  const targets = servers.filter((s) => s.node && s.id !== source?.id)
  const [chosen, setChosen] = useState(targetId ?? targets[0]?.id ?? '')
  const start = useStartNodeMove(workload.kind, workload.name)
  const preview = useQuery(
    movePreviewQueryOptions(workload.kind, workload.name, chosen),
  )
  const allowed = preview.data?.allowed === true && !preview.isFetching

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={tm('move.title', { name: workload.name })}
      subtitle={t('zones.move.from', {
        name: source?.name || t('zones.thisServer'),
      })}
    >
      <div className="space-y-3 text-sm">
        {targets.length === 0 ? (
          <p className="text-muted-foreground">{tm('move.noTargets')}</p>
        ) : (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <label htmlFor="canvas-move-target" className="font-medium">
                {tm('move.targetLabel')}
              </label>
              <NativeSelect
                id="canvas-move-target"
                value={chosen}
                onChange={(e) => {
                  setChosen(e.target.value)
                  start.reset()
                }}
              >
                {targets.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </NativeSelect>
            </div>
            <div
              role="status"
              className="rounded-lg border border-border bg-muted/30 p-3"
            >
              {preview.isFetching ? (
                <p className="text-muted-foreground">
                  {t('zones.move.checking')}
                </p>
              ) : preview.isError ? (
                <p role="alert" className="text-destructive">
                  {t('zones.move.noCheck', { reason: preview.error.message })}
                </p>
              ) : preview.data ? (
                <MovePreviewFacts preview={preview.data} />
              ) : null}
            </div>
          </>
        )}
        {targets.length > 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('zones.follow.cancelNote')}
          </p>
        ) : null}
        {start.error ? (
          <Alert variant="destructive">
            <AlertDescription>{start.error.message}</AlertDescription>
          </Alert>
        ) : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {tm('move.cancel')}
        </Button>
        {targets.length > 0 && !preview.isFetching && !allowed ? (
          <Button
            type="button"
            variant="outline"
            onClick={() => void preview.refetch()}
          >
            {t('zones.move.again')}
          </Button>
        ) : null}
        <Button
          type="button"
          disabled={!allowed || start.isPending}
          onClick={() =>
            start.mutate(chosen, {
              onSuccess: (m) => {
                onStarted(m.id)
                onClose()
              },
            })
          }
        >
          {start.isPending ? tm('move.starting') : tm('move.start')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 66f7921ce3a6
