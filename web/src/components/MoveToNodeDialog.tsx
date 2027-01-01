import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import {
  ArrowLeftRightGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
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
import { SetupLink } from '@/components/SetupLink'
import { LoadError } from '@/components/LoadError'
import { toast } from '@/components/ui/toast'
import { useNodeListOptional } from '../queries/nodes'
import {
  movePreviewQueryOptions,
  useNodeMove,
  useStartNodeMove,
} from '../queries/nodeMoves'
import { formatSize } from '@/lib/format'
import type { NodeResource } from '../types/nodeDetail'
import type { MovePreview } from '../types/nodeMoves'
import { MoveFailedActions } from './MoveFailedActions'
import { MoveRemedy } from './MoveRemedy'
import { PresetCards } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { MoveStatusBadge, NodeMoveSteps } from './nodes/NodeMoveSteps'

// Empty string is not a valid Select item value in Base UI.
const AUTOMATIC_VALUE = '__auto__'

type MoveToNodeKind = 'app' | 'database'

function isEligible(n: NodeResource): boolean {
  return n.schedulable && n.status === 'online'
}

function effectiveCurrentNode(
  nodes: NodeResource[],
  currentNodeId: string | undefined,
): string {
  if (currentNodeId) {
    return currentNodeId
  }
  return nodes.find((n) => n.is_local)?.id ?? ''
}

// The server's dry run for the picked target.
function PickedMovePreview({ preview }: { preview: MovePreview }) {
  const t = useUntypedNamespaceT('liftMove')
  if (!preview.allowed) {
    return (
      <div className="space-y-1">
        <p className="font-medium text-destructive">{t('cannot')}</p>
        <p className="break-words">{preview.refusal}</p>
        {preview.retryable ? (
          <p className="text-muted-foreground">{t('retryable')}</p>
        ) : null}
        {preview.remedy ? <MoveRemedy command={preview.remedy} /> : null}
      </div>
    )
  }
  const size = !preview.stateful
    ? t('noData')
    : preview.data_size_bytes === undefined
      ? t('sizeUnknown')
      : formatSize(preview.data_size_bytes)
  const rows = [
    { label: t('dataSize'), value: size },
    {
      label: t('downtime'),
      value: t(preview.downtime ? 'downtimeYes' : 'downtimeNo'),
    },
  ]
  const method = preview.method ?? preview.image_transfer
  if (method && method !== 'none') {
    rows.push({ label: t('method'), value: t(`methods.${method}`) })
  }
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
      {rows.map((row) => (
        <div key={row.label} className="contents">
          <dt className="text-muted-foreground">{row.label}</dt>
          <dd>{row.value}</dd>
        </div>
      ))}
    </dl>
  )
}

// One dialog for both app and database overviews: starts a verified move
// (POST .../move), then polls the move and shows each phase as it runs.
export function MoveToNodeDialog({
  kind,
  name,
  currentNodeId,
  volumeNames = [],
}: {
  kind: MoveToNodeKind
  name: string
  currentNodeId?: string
  volumeCount?: number
  volumeNames?: string[]
}) {
  const { t } = useTranslation('nodeMove')
  const tx = useUntypedNamespaceT('connectSetup')
  const tl = useUntypedNamespaceT('liftMove')
  const [open, setOpen] = useState(false)
  const [chosenNodeId, setChosenNodeId] = useState<string | null>(null)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [moveId, setMoveId] = useState<string | null>(null)
  const start = useStartNodeMove(kind, name)
  const move = useNodeMove(moveId)

  const nodeList = useNodeListOptional()
  const nodes = nodeList.data ?? []
  const currentId = effectiveCurrentNode(nodes, currentNodeId)
  const targets = nodes.filter((n) => n.id !== currentId)

  const targetNodeId = chosenNodeId ?? AUTOMATIC_VALUE
  // Automatic placement has no single target to dry run.
  const pickedNodeId = targetNodeId === AUTOMATIC_VALUE ? '' : targetNodeId
  const previewOptions = movePreviewQueryOptions(kind, name, pickedNodeId)
  const preview = useQuery({
    ...previewOptions,
    enabled: open && moveId === null && pickedNodeId !== '',
  })
  // A failed check does not block: the server validates the move again.
  const previewBlocks =
    pickedNodeId !== '' &&
    (preview.isFetching || preview.data?.allowed === false)

  const status = move.data?.status
  const running =
    start.isPending || (moveId !== null && (!status || status === 'running'))
  const failed = status === 'failed' || status === 'rolled_back'

  useEffect(() => {
    if (status === 'succeeded') {
      toast.add({ title: t('move.toastSucceeded', { name }), type: 'success' })
    }
  }, [status, name, t])

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      start.reset()
      setMoveId(null)
      setChosenNodeId(null)
      setAdvancedOpen(false)
    }
  }

  function handleMove() {
    start.mutate(pickedNodeId, { onSuccess: (m) => setMoveId(m.id) })
  }

  function optionLabel(n: NodeResource): string {
    const notes: string[] = []
    if (n.is_local) {
      notes.push(t('move.controlPlane'))
    }
    if (!n.schedulable) {
      notes.push(t('move.cordoned'))
    } else if (n.status === 'offline') {
      notes.push(t('move.offline'))
    }
    return notes.length === 0 ? n.name : `${n.name} (${notes.join(', ')})`
  }

  const selectedLabel =
    targetNodeId === AUTOMATIC_VALUE
      ? t('move.automatic')
      : (targets.find((n) => n.id === targetNodeId)?.name ?? targetNodeId)

  const noTargets = nodeList.isSuccess && targets.length === 0
  const noReady =
    nodeList.isSuccess && targets.length > 0 && !targets.some(isEligible)
  const cards = [
    {
      id: AUTOMATIC_VALUE,
      label: tx('moveNode.automaticCard'),
      caption: tx('moveNode.automaticCaption'),
    },
    ...targets.filter(isEligible).map((n) => ({
      id: n.id,
      label: n.name,
      caption:
        n.resource_count === undefined
          ? tx('moveNode.reasonReady')
          : tx('moveNode.workloads', { count: n.resource_count }),
    })),
  ]

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        <DialogTrigger
          render={<Button type="button" variant="outline" size="sm" />}
        >
          <ArrowLeftRightGlassIcon className="size-5" aria-hidden="true" />
          {t('move.trigger')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('move.title', { name })}</DialogTitle>
          <DialogDescription>
            {kind === 'app'
              ? t('move.descriptionApp')
              : t('move.descriptionDatabase')}
          </DialogDescription>
        </ModalHeader>

        {moveId === null ? (
          <>
            {nodeList.isLoadingError ? (
              <LoadError
                error={nodeList.error}
                onRetry={() => void nodeList.refetch()}
              />
            ) : null}
            {noTargets ? (
              <p className="text-sm text-muted-foreground">
                {t('move.noTargets')}{' '}
                <SetupLink to="/nodes" labelKey="addServer" />
              </p>
            ) : (
              <RecommendFirstShell
                bare
                label={t('move.targetLabel')}
                advancedOpen={advancedOpen}
                onAdvancedChange={setAdvancedOpen}
                advancedLabel={tx('moveNode.advanced')}
                onSubmit={() => undefined}
                recommended={
                  <div className="space-y-2">
                    <PresetCards
                      ariaLabel={tx('moveNode.cardsLabel')}
                      cards={cards}
                      value={targetNodeId}
                      onChange={setChosenNodeId}
                      className="sm:grid-cols-2 lg:grid-cols-2"
                    />
                    {noReady ? (
                      <p
                        role="status"
                        className="text-sm text-muted-foreground"
                      >
                        {tx('moveNode.noReady')}
                      </p>
                    ) : null}
                  </div>
                }
                advanced={
                  <div className="space-y-1.5">
                    <label
                      htmlFor="move-target-node"
                      className="text-sm font-medium text-foreground"
                    >
                      {t('move.targetLabel')}
                    </label>
                    <Select
                      value={targetNodeId}
                      onValueChange={(value) => {
                        if (value) {
                          setChosenNodeId(value)
                        }
                      }}
                    >
                      <SelectTrigger id="move-target-node" className="w-full">
                        <SelectValue>{selectedLabel}</SelectValue>
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value={AUTOMATIC_VALUE}>
                          {t('move.automatic')}
                        </SelectItem>
                        {targets.map((n) => (
                          <SelectItem
                            key={n.id}
                            value={n.id}
                            disabled={!isEligible(n)}
                          >
                            {optionLabel(n)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                }
              />
            )}

            {pickedNodeId !== '' && !noTargets ? (
              <div
                role="status"
                className="rounded-lg border border-border bg-muted/30 p-3 text-sm"
              >
                {preview.isFetching ? (
                  <p className="text-muted-foreground">{tl('checking')}</p>
                ) : preview.isError ? (
                  <p role="alert" className="text-destructive">
                    {tl('noCheck', { reason: preview.error.message })}
                  </p>
                ) : preview.data ? (
                  <PickedMovePreview preview={preview.data} />
                ) : null}
              </div>
            ) : null}

            {volumeNames.length > 0 ? (
              <p className="flex items-start gap-1.5 text-sm text-muted-foreground">
                <TriangleAlertGlassIcon
                  className="mt-0.5 size-6 shrink-0 text-amber-500"
                  aria-hidden="true"
                />
                <span>
                  {t('move.statefulWarning', {
                    name,
                    volumes: volumeNames.join(', '),
                  })}
                </span>
              </p>
            ) : kind === 'app' ? (
              <p className="text-sm text-muted-foreground">
                {t('move.statelessNote', { name })}
              </p>
            ) : null}
          </>
        ) : (
          <div className="space-y-2 rounded-md border border-border p-2">
            {move.data ? (
              <>
                <MoveStatusBadge status={move.data.status} />
                <NodeMoveSteps move={move.data} />
              </>
            ) : (
              <p className="text-xs text-muted-foreground">
                {t('move.moving')}
              </p>
            )}
          </div>
        )}

        {start.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{start.error.message}</AlertDescription>
          </Alert>
        ) : null}

        {move.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{move.error.message}</AlertDescription>
          </Alert>
        ) : null}

        {failed ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>
              <p>{move.data?.error || t('move.failedFallback')}</p>
              <p>
                {status === 'rolled_back'
                  ? t('move.rolledBackHint', { name })
                  : t('move.failedHint')}
              </p>
            </AlertDescription>
          </Alert>
        ) : null}

        {failed && move.data ? (
          <MoveFailedActions
            move={move.data}
            retrying={start.isPending}
            onRetry={() =>
              start.mutate(move.data.to_node_id, {
                onSuccess: (m) => setMoveId(m.id),
              })
            }
          />
        ) : null}

        <ModalFooter>
          {status === 'succeeded' || failed ? (
            <Button type="button" onClick={() => handleOpenChange(false)}>
              {status === 'succeeded' ? t('move.done') : t('move.close')}
            </Button>
          ) : (
            <>
              <Button
                type="button"
                variant="outline"
                onClick={() => handleOpenChange(false)}
              >
                {running && moveId !== null
                  ? t('move.close')
                  : t('move.cancel')}
              </Button>
              {moveId === null ? (
                <Button
                  type="button"
                  disabled={start.isPending || noTargets || previewBlocks}
                  onClick={handleMove}
                >
                  {start.isPending ? t('move.starting') : t('move.start')}
                </Button>
              ) : null}
            </>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
