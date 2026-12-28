import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import type { AppDetail } from '../../types/appDetail'
import type { ReconcileCondition } from '../../types/deploy'
import { AppHealthTimeline } from '../AppHealthTimeline'
import { AppOverview } from '../AppOverview'
import { PlacementCard } from '../PlacementCard'
import { AppPreflightCard } from '../PreflightPanel'
import { ConditionsPanel } from '../ConditionsPanel'
import { PlacementLabel } from '../PlacementLabel'
import { useNodeListOptional } from '../../queries/nodes'

/** A state line plus a button to the full configuration grid, conditions and preflight. */
export function DetailsSection({
  app,
  conditions,
  isStatic = false,
}: {
  app: AppDetail
  conditions: ReconcileCondition[]
  /** Static sites have no container to place or preflight. */
  isStatic?: boolean
}) {
  const { t } = useTranslation('appOverview')
  const [open, setOpen] = useState(false)
  const { data: nodes } = useNodeListOptional()
  const passing = conditions.filter((c) => c.Status === 'True').length
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0 text-sm">
          <p className="font-medium">{t('detailsTrigger')}</p>
          <p className="flex flex-wrap items-center gap-x-2 text-muted-foreground">
            <span>
              {conditions.length === 0
                ? t('detailsNoChecks')
                : t('detailsChecks', {
                    passing,
                    total: conditions.length,
                  })}
            </span>
            {isStatic ? null : (
              <PlacementLabel nodeId={app.node_id ?? ''} nodes={nodes} />
            )}
          </p>
        </div>
        <CollapsibleTrigger
          className="w-auto"
          render={<Button type="button" variant="outline" size="sm" />}
        >
          {open ? t('detailsHide') : t('detailsShow')}
        </CollapsibleTrigger>
      </div>
      <CollapsiblePanel>
        <div className="space-y-6 pt-4">
          <AppHealthTimeline appName={app.name} />
          <AppOverview app={app} />
          {isStatic ? null : (
            <>
              <PlacementCard
                kind="app"
                name={app.name}
                currentNodeId={app.node_id}
                volumeNames={app.volumes?.map((v) => v.name) ?? []}
              />
              <AppPreflightCard appName={app.name} />
            </>
          )}
          <ConditionsPanel conditions={conditions} appName={app.name} />
        </div>
      </CollapsiblePanel>
    </Collapsible>
  )
}
