import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useNodeFailureSimulation } from '../../../queries/placementDecision'
import type { ZoneServer } from './zoneModel'

// Dry run only: the simulation endpoint never changes anything.
export function WhatIfDialog({
  server,
  onClose,
}: {
  server: ZoneServer
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const sim = useNodeFailureSimulation(server.id)
  const data = sim.data
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('zones.failure.title', { name: server.name })}
      subtitle={t('zones.failure.subtitle')}
    >
      {sim.isPending ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('zones.failure.running')}
        </p>
      ) : sim.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{sim.error.message}</AlertDescription>
        </Alert>
      ) : data ? (
        <div className="space-y-3 text-sm">
          <p role="status" className="font-medium">
            {t('zones.failure.summary', {
              displaced: data.displaced,
              unplaced: data.unplaced,
            })}
          </p>
          {data.placed.length > 0 ? (
            <ul className="space-y-1">
              {data.placed.map((p) => (
                <li
                  key={p.name}
                  className="flex flex-wrap items-baseline justify-between gap-2 rounded-lg border border-border px-3 py-1.5"
                >
                  <span className="font-medium">{p.name}</span>
                  <span
                    className={
                      p.unplaced ? 'text-destructive' : 'text-muted-foreground'
                    }
                  >
                    {p.unplaced
                      ? t('zones.failure.stays', { reason: p.unplaced })
                      : t('zones.failure.movesTo', {
                          name: p.node_name ?? p.node_id ?? '',
                        })}
                  </span>
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('zones.failure.close')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 42f79eef860f
