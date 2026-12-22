import { useQueries } from '@tanstack/react-query'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  nodeFailureSimulationQueryOptions,
  useFailureSimulation,
} from '../../../queries/placementDecision'
import { exactZone, outcomes } from './areaFailure'
import { OutcomeList } from './OutcomeList'
import type { ZoneServer } from './zoneModel'

export interface FailureArea {
  name: string
  servers: ZoneServer[]
}

// Dry run for a whole cloud or region: nothing is changed.
export default function AreaWhatIfDialog({
  area,
  servers,
  onClose,
}: {
  area: FailureArea
  servers: ZoneServer[]
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const zone = exactZone(area.servers, servers)
  const zoneSim = useFailureSimulation(zone)
  const nodeSims = useQueries({
    queries: (zone ? [] : area.servers).map((s) =>
      nodeFailureSimulationQueryOptions(s.id),
    ),
  })
  const sims = zone ? [zoneSim] : nodeSims
  const error = sims.find((s) => s.isError)?.error
  const pending = sims.some((s) => s.isPending)
  const items = outcomes(
    sims.flatMap((s) => (s.data ? [s.data] : [])),
    new Set(area.servers.map((s) => s.id)),
  )
  const down = items.filter((o) => o.state !== 'moves').length

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('zones.failure.title', { name: area.name })}
      subtitle={t('zones.failure.subtitle')}
    >
      <div className="space-y-3 text-sm">
        <p className="text-muted-foreground">
          {t('zones.area.lost', {
            names: area.servers.map((s) => s.name).join(', '),
          })}
        </p>
        {area.servers.some((s) => s.isLocal) ? (
          <Alert variant="destructive">
            <AlertDescription>{t('zones.area.controlPlane')}</AlertDescription>
          </Alert>
        ) : null}
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        ) : pending ? (
          <p role="status" className="text-muted-foreground">
            {t('zones.failure.running')}
          </p>
        ) : (
          <>
            <p role="status" className="font-medium">
              {items.length === 0
                ? t('zones.area.nothing')
                : t('zones.area.summary', {
                    down,
                    moves: items.length - down,
                  })}
            </p>
            <OutcomeList items={items} />
            {!zone && area.servers.length > 1 && items.length > 0 ? (
              <p className="text-xs text-muted-foreground">
                {t('zones.area.approximate')}
              </p>
            ) : null}
          </>
        )}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('zones.failure.close')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: a624675fcb10
