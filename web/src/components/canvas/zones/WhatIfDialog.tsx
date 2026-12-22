import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useNodeFailureSimulation } from '../../../queries/placementDecision'
import { outcomes } from './areaFailure'
import { OutcomeList } from './OutcomeList'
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
          <OutcomeList items={outcomes([data], new Set([server.id]))} />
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
