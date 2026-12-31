import { BriefText } from '@/components/ui/brief-text'
import { lazy, Suspense, useState } from 'react'
import type { DialogControl } from './dialogControl'
import { useTranslation } from 'react-i18next'
import { MaximizeGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useCordonNode, useNodes } from '../queries/nodes'
import { useQuery } from '@tanstack/react-query'
import {
  fetchNodeDrains,
  nodeMoveKeys,
  useNodeDrain,
  useNodeDrainPlan,
  useStartNodeDrain,
} from '../queries/nodeMoves'
import { readZoneDrain } from '../lib/zoneDrainResume'
import type { NodeResource } from '../types/nodeDetail'
import { DrainStatusBadge, NodeDrainProgress } from './nodes/NodeDrainProgress'

const ZoneDrainPanel = lazy(() =>
  import('./nodes/ZoneDrainPanel').then((m) => ({ default: m.ZoneDrainPanel })),
)

// Empty string is not a valid Select item value in Base UI.
const AUTOMATIC_VALUE = '__auto__'

// Drain starts a background job: the dialog polls it and lists each move
// with its phase, so the operator can watch it or close it and come back
// through the node's Drains card.
export function DrainNodeDialog({
  node,
  control,
}: {
  node: NodeResource
  control?: DialogControl
}) {
  const { t } = useTranslation('nodes')
  const [internalOpen, setInternalOpen] = useState(false)
  const open = control?.open ?? internalOpen
  const setOpen = (next: boolean) => {
    setInternalOpen(next)
    control?.onOpenChange?.(next)
  }
  const [targetNodeId, setTargetNodeId] = useState(AUTOMATIC_VALUE)
  const [drainId, setDrainId] = useState<string | null>(null)
  const initialScope = (): 'node' | 'zone' =>
    node.zone && readZoneDrain()?.zone === node.zone ? 'zone' : 'node'
  const [scope, setScope] = useState(initialScope)
  const { data: nodes } = useNodes()
  // A drain outlives the dialog and the page, so reopening must show it.
  const drains = useQuery({
    queryKey: nodeMoveKeys.drains(node.id),
    queryFn: ({ signal }) => fetchNodeDrains(node.id, signal),
    enabled: open && drainId === null,
    retry: false,
  })
  const inFlight = drains.isFetchedAfterMount
    ? drains.data?.find((d) => d.status === 'running')
    : undefined
  if (open && drainId === null && inFlight) {
    setDrainId(inFlight.id)
  }
  const start = useStartNodeDrain()
  const drain = useNodeDrain(drainId)
  const cordon = useCordonNode()
  const planTarget = targetNodeId === AUTOMATIC_VALUE ? '' : targetNodeId
  const plan = useNodeDrainPlan(
    node.id,
    planTarget,
    open && scope === 'node' && drainId === null,
  )

  const otherNodes = nodes.filter((n) => n.id !== node.id)
  const nothingCanMove = plan.data?.moves === 0 && plan.data.stays > 0

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      start.reset()
      cordon.reset()
      setDrainId(null)
      setScope(initialScope())
      setTargetNodeId(AUTOMATIC_VALUE)
    }
  }

  function handleDrain() {
    const target = targetNodeId === AUTOMATIC_VALUE ? '' : targetNodeId
    start.mutate(
      { id: node.id, targetNodeId: target },
      { onSuccess: (d) => setDrainId(d.id) },
    )
  }

  const current = drain.data
  const targetLabel =
    targetNodeId === AUTOMATIC_VALUE
      ? t('drain.automatic')
      : (otherNodes.find((n) => n.id === targetNodeId)?.name ?? targetNodeId)

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="md"
      trigger={
        control?.hideTrigger ? null : (
          <DialogTrigger
            render={<Button type="button" variant="outline" size="sm" />}
          >
            <MaximizeGlassIcon className="size-5" aria-hidden="true" />
            {t('drain.trigger')}
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        {scope === 'zone' ? (
          <>
            <ModalHeader>
              <DialogTitle>{t('drain.zone.title')}</DialogTitle>
              <DialogDescription>
                {t('drain.zone.description')}
              </DialogDescription>
            </ModalHeader>
            <Suspense fallback={null}>
              <ZoneDrainPanel
                initialZone={node.zone ?? ''}
                onClose={() => handleOpenChange(false)}
                onBack={() => setScope('node')}
              />
            </Suspense>
          </>
        ) : drainId ? (
          <>
            <ModalHeader>
              <DialogTitle className="flex items-center gap-2">
                {t('drain.title', { name: node.name })}
                {current ? <DrainStatusBadge status={current.status} /> : null}
              </DialogTitle>
              <DialogDescription>
                {current?.status === 'running' || !current
                  ? t('drain.runningHint')
                  : null}
              </DialogDescription>
            </ModalHeader>
            {drain.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{drain.error.message}</AlertDescription>
              </Alert>
            ) : null}
            {current ? <NodeDrainProgress drain={current} /> : null}
            <ModalFooter>
              <Button type="button" onClick={() => handleOpenChange(false)}>
                {t('drain.close')}
              </Button>
            </ModalFooter>
          </>
        ) : (
          <>
            <ModalHeader>
              <DialogTitle className="flex items-center gap-1.5">
                <TriangleAlertGlassIcon
                  className="size-6 text-amber-600"
                  aria-hidden="true"
                />
                {t('drain.title', { name: node.name })}
              </DialogTitle>
              <DialogDescription render={<div />}>
                <BriefText text={t('drain.description')} />
              </DialogDescription>
            </ModalHeader>

            <div className="space-y-1.5">
              <label
                htmlFor="drain-target-node"
                className="text-sm font-medium text-foreground"
              >
                {t('drain.targetLabel')}
              </label>
              <Select
                value={targetNodeId}
                onValueChange={(value) => {
                  if (value) {
                    setTargetNodeId(value)
                  }
                }}
              >
                <SelectTrigger id="drain-target-node" className="w-full">
                  <SelectValue>{targetLabel}</SelectValue>
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={AUTOMATIC_VALUE}>
                    {t('drain.automatic')}
                  </SelectItem>
                  {otherNodes.map((n) => (
                    <SelectItem
                      key={n.id}
                      value={n.id}
                      disabled={!n.schedulable}
                    >
                      {n.name}
                      {n.schedulable ? '' : ` (${t('drain.cordoned')})`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <Button
              type="button"
              variant="link"
              size="sm"
              className="px-0"
              onClick={() => setScope('zone')}
            >
              {t('drain.zone.switch')}
            </Button>

            <section aria-labelledby="drain-plan-title" className="space-y-2">
              <h3
                id="drain-plan-title"
                className="text-sm font-medium text-foreground"
              >
                {t('drain.plan.title')}
              </h3>
              {plan.isPending ? (
                <p role="status" className="text-sm text-muted-foreground">
                  {t('drain.plan.loading')}
                </p>
              ) : plan.isError ? (
                <div className="flex flex-wrap items-center gap-2">
                  <p role="alert" className="text-sm text-tone-warning">
                    {t('drain.plan.failed')}
                  </p>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={plan.isFetching}
                    onClick={() => void plan.refetch()}
                  >
                    {t('drain.plan.retry')}
                  </Button>
                </div>
              ) : plan.data.items.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {t('drain.plan.empty')}
                </p>
              ) : (
                <>
                  <p className="text-sm text-muted-foreground">
                    {t('drain.plan.summary', {
                      moves: plan.data.moves,
                      stays: plan.data.stays,
                    })}
                  </p>
                  <div className="max-h-56 overflow-y-auto rounded-md border">
                    <div className="overflow-x-auto">
                      <table className="w-full text-left text-sm">
                        <thead className="text-xs text-muted-foreground">
                          <tr>
                            <th scope="col" className="px-3 py-1.5 font-medium">
                              {t('drain.plan.colItem')}
                            </th>
                            <th scope="col" className="px-3 py-1.5 font-medium">
                              {t('drain.plan.colTo')}
                            </th>
                          </tr>
                        </thead>
                        <tbody className="divide-y">
                          {plan.data.items.map((it) => (
                            <tr key={`${it.kind}/${it.name}`}>
                              <td className="px-3 py-1.5">
                                <span className="text-xs text-muted-foreground">
                                  {it.kind}
                                </span>{' '}
                                {it.name}
                              </td>
                              <td
                                className={
                                  it.target_node
                                    ? 'px-3 py-1.5'
                                    : 'px-3 py-1.5 text-tone-warning'
                                }
                              >
                                {it.target_node?.name ?? it.reason}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  </div>
                  {nothingCanMove ? (
                    <p role="alert" className="text-sm text-tone-warning">
                      {t('drain.plan.nothingMoves')}
                    </p>
                  ) : plan.data.stays > 0 ? (
                    <p className="text-xs text-muted-foreground">
                      {t('drain.plan.staysHint')}
                    </p>
                  ) : null}
                </>
              )}
            </section>

            {start.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{start.error.message}</AlertDescription>
              </Alert>
            ) : null}

            {cordon.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{cordon.error.message}</AlertDescription>
              </Alert>
            ) : null}

            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                onClick={() => handleOpenChange(false)}
              >
                {t('drain.cancel')}
              </Button>
              {nothingCanMove ? (
                <Button
                  type="button"
                  disabled={cordon.isPending}
                  onClick={() =>
                    cordon.mutate(node.id, {
                      onSuccess: () => handleOpenChange(false),
                    })
                  }
                >
                  {cordon.isPending
                    ? t('drain.cordoning')
                    : t('drain.cordonOnly')}
                </Button>
              ) : (
                <Button
                  type="button"
                  disabled={start.isPending || plan.isPending || plan.isError}
                  onClick={handleDrain}
                >
                  {start.isPending ? t('drain.starting') : t('drain.start')}
                </Button>
              )}
            </ModalFooter>
          </>
        )}
      </div>
    </ModalShell>
  )
}
