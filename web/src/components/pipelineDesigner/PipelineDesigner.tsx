import { LoadError } from '@/components/LoadError'
import {
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
  type PointerEvent,
} from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { PencilGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { cn } from '@/lib/utils'
import {
  CARD_HEADER,
  CARD_WIDTH,
  layoutDesign,
  STAGE_BAND,
  STEP_ROW,
} from '../../lib/pipelineDesign'
import { neighborKey, type Direction } from '../../lib/pipelineGraph'
import { nodeListQueryOptions } from '../../queries/nodes'
import { usePipelineDefinitionGraph } from '../../queries/pipelines'
import type { PipelineDefinitionGraphData } from '../../types/pipelines'
import JobPanel from './JobPanel'
import { useDesignerEdits } from './useDesignerEdits'

const ARROWS: Record<string, Direction> = {
  ArrowLeft: 'left',
  ArrowRight: 'right',
  ArrowUp: 'up',
  ArrowDown: 'down',
}

function clip(text: string, max: number): string {
  return text.length > max ? `${text.slice(0, max - 1)}…` : text
}

function nextJobKey(taken: string[]): string {
  let n = 1
  while (taken.includes(`job-${n}`)) {
    n++
  }
  return `job-${n}`
}

// Editable only when onChange is given; the server rewrites the YAML for every edit.
export default function PipelineDesigner({
  yaml,
  source = yaml,
  onSelectJob,
  onChange,
  onShowYaml,
  notifyChannels,
}: {
  yaml: string
  source?: string
  onSelectJob?: (key: string) => void
  onChange?: (next: string) => void
  onShowYaml?: () => void
  notifyChannels?: { value: string; label: string }[]
}) {
  const { t } = useTranslation('pipelines')
  const edits = useDesignerEdits(source, onChange)
  const [editing, setEditing] = useState(false)
  const servers = useQuery({
    ...nodeListQueryOptions(),
    retry: false,
    enabled: editing,
  })
  const [doomed, setDoomed] = useState('')
  const [drag, setDrag] = useState<{ from: string; x: number; y: number }>()
  const { data, error, refetch } = usePipelineDefinitionGraph(
    source === edits.result ? source : yaml,
  )
  // The last readable graph stays up while the YAML is mid edit.
  const [last, setLast] = useState<PipelineDefinitionGraphData>()
  if (data && data !== last) {
    setLast(data)
  }
  const layout = useMemo(() => (last ? layoutDesign(last) : null), [last])
  const [selected, setSelected] = useState('')
  const svgRef = useRef<SVGSVGElement>(null)

  const select = (key: string) => {
    setSelected(key)
    onSelectJob?.(key)
  }

  const jobs = last?.nodes.map((n) => n.key) ?? []
  const current = editing
    ? last?.nodes.find((n) => n.key === selected)
    : undefined

  const addJob = (stage?: string) => {
    const job = nextJobKey(jobs)
    edits.apply({ op: 'add_job', job, stage }, () => setSelected(job))
  }

  const focusJob = (key: string | undefined) =>
    Array.from(
      svgRef.current?.querySelectorAll<SVGGElement>('[data-job]') ?? [],
    )
      .find((el) => el.getAttribute('data-job') === key)
      ?.focus()

  const point = (e: PointerEvent) => {
    const box = svgRef.current?.getBoundingClientRect()
    return { x: e.clientX - (box?.left ?? 0), y: e.clientY - (box?.top ?? 0) }
  }

  const dragFrom = layout?.nodes.find((n) => n.id === drag?.from)

  const onKeyDown = (e: KeyboardEvent<SVGGElement>, key: string) => {
    if (editing && (e.key === 'Delete' || e.key === 'Backspace')) {
      e.preventDefault()
      setDoomed(key)
      return
    }
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      select(key)
      return
    }
    const dir = ARROWS[e.key]
    if (!dir || !layout) {
      return
    }
    e.preventDefault()
    focusJob(neighborKey(layout, key, dir))
  }

  const linked = (e: { from: string; to: string }) =>
    e.from === selected || e.to === selected

  return (
    <section
      aria-label={t('definitionGraph.title')}
      className="flex min-w-0 flex-col gap-1.5 rounded-lg border border-border p-3"
    >
      <div className="flex flex-wrap items-start gap-2">
        <div className="min-w-0 flex-1 basis-48">
          <h3 className="text-sm font-semibold text-foreground">
            {t('definitionGraph.title')}
          </h3>
          <p className="text-xs text-muted-foreground">
            {editing ? t('designer.hint') : t('definitionGraph.description')}
            {layout && layout.stages.length > 1
              ? ` ${t('definitionGraph.stageOrder')}`
              : ''}
          </p>
        </div>
        {edits.changes > 0 ? (
          <Button size="sm" variant="ghost" onClick={onShowYaml}>
            {t('designer.changes', { count: edits.changes })}
          </Button>
        ) : null}
        {editing ? (
          <Button
            size="sm"
            variant="outline"
            disabled={edits.pending || !layout}
            onClick={() => addJob()}
          >
            <PlusGlassIcon size="1.4em" aria-hidden="true" />
            {t('designer.addJob')}
          </Button>
        ) : null}
        {onChange ? (
          <Button
            size="sm"
            variant={editing ? 'default' : 'outline'}
            aria-pressed={editing}
            onClick={() => {
              setEditing(!editing)
              edits.clearError()
            }}
          >
            <PencilGlassIcon size="1.4em" aria-hidden="true" />
            {t('designer.edit')}
          </Button>
        ) : null}
      </div>
      {edits.error ? (
        <p role="alert" className="text-xs text-destructive">
          {edits.error.message}
        </p>
      ) : null}
      {error && layout ? (
        <p role="status" className="text-xs text-tone-warning">
          {t('definitionGraph.stale')}
        </p>
      ) : null}
      {!layout || layout.nodes.length === 0 ? (
        error ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : (
          <p className="text-xs text-muted-foreground">
            {t('definitionGraph.empty')}
          </p>
        )
      ) : (
        <div className="flex flex-col gap-2">
          <div className="max-h-[24rem] min-w-0 overflow-auto rounded-md bg-muted/20">
            <svg
              ref={svgRef}
              width={layout.width}
              height={layout.height}
              role="group"
              aria-label={t('definitionGraph.canvas')}
              className="block"
              onPointerMove={(e) => {
                if (drag) {
                  setDrag({ ...drag, ...point(e) })
                }
              }}
              onPointerUp={() => setDrag(undefined)}
              onPointerLeave={() => setDrag(undefined)}
            >
              {layout.stages.map((s) => (
                <g key={s.name}>
                  <rect
                    x={s.x - 4}
                    y={2}
                    width={s.width + 8}
                    height={STAGE_BAND - 4}
                    rx={6}
                    className="fill-muted"
                  />
                  <text
                    x={s.x + 6}
                    y={STAGE_BAND / 2}
                    dominantBaseline="central"
                    className="fill-foreground text-xs font-semibold"
                  >
                    <title>{`${t('definitionGraph.stage')}: ${s.name}`}</title>
                    {clip(s.name, 28)}
                  </text>
                  {editing ? (
                    <g
                      role="button"
                      tabIndex={0}
                      aria-label={t('designer.addToStage', { name: s.name })}
                      className="group cursor-pointer outline-none"
                      onClick={() => addJob(s.name)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          addJob(s.name)
                        }
                      }}
                    >
                      <rect
                        x={s.x + s.width - 20}
                        y={3}
                        width={20}
                        height={STAGE_BAND - 6}
                        rx={4}
                        className="fill-card stroke-border group-focus-visible:stroke-ring group-focus-visible:stroke-2"
                      />
                      <text
                        x={s.x + s.width - 10}
                        y={STAGE_BAND / 2}
                        textAnchor="middle"
                        dominantBaseline="central"
                        aria-hidden="true"
                        className="fill-foreground text-xs font-semibold"
                      >
                        +
                      </text>
                    </g>
                  ) : null}
                </g>
              ))}
              <g fill="none" aria-hidden="true">
                {layout.edges.map((e) => (
                  <path
                    key={`${e.from}>${e.to}`}
                    d={e.path}
                    data-edge=""
                    className={cn(
                      linked(e)
                        ? 'stroke-primary stroke-2'
                        : 'stroke-muted-foreground/50 stroke-[1.5]',
                    )}
                  />
                ))}
              </g>
              {layout.nodes.map((n) => {
                const needs =
                  n.waitsFor.length > 0
                    ? `${t('definitionGraph.needs')}: ${n.waitsFor.join(', ')}`
                    : t('definitionGraph.noDeps')
                const label = [
                  n.name,
                  n.stage ? `${t('definitionGraph.stage')}: ${n.stage}` : '',
                  needs,
                  `${t('definitionGraph.steps')}: ${[...n.steps].join(', ')}`,
                ]
                  .filter(Boolean)
                  .join('. ')
                return (
                  <g
                    key={n.id}
                    transform={`translate(${n.x} ${n.y})`}
                    role="button"
                    tabIndex={0}
                    aria-pressed={selected === n.id}
                    aria-label={label}
                    data-job={n.id}
                    className="group cursor-pointer outline-none"
                    onClick={() => select(n.id)}
                    onKeyDown={(e) => onKeyDown(e, n.id)}
                    onPointerUp={() => {
                      if (drag && drag.from !== n.id) {
                        edits.apply({
                          op: 'add_need',
                          job: n.id,
                          need: drag.from,
                        })
                      }
                    }}
                  >
                    <title>{needs}</title>
                    <rect
                      width={CARD_WIDTH}
                      height={n.height}
                      rx={8}
                      className={cn(
                        'fill-card group-focus-visible:stroke-ring group-focus-visible:stroke-2',
                        selected === n.id
                          ? 'stroke-primary stroke-2'
                          : 'stroke-border',
                      )}
                    />
                    <text
                      x={10}
                      y={CARD_HEADER / 2}
                      dominantBaseline="central"
                      className="fill-foreground text-xs font-semibold"
                    >
                      {clip(n.name, 28)}
                    </text>
                    <line
                      x1={0}
                      x2={CARD_WIDTH}
                      y1={CARD_HEADER}
                      y2={CARD_HEADER}
                      className="stroke-border"
                    />
                    {n.steps.map((step, i) => (
                      <text
                        key={i}
                        x={10}
                        y={CARD_HEADER + 3 + i * STEP_ROW + STEP_ROW / 2}
                        dominantBaseline="central"
                        className="fill-muted-foreground font-mono text-xs"
                      >
                        {clip(`${i + 1}. ${step}`, 27)}
                      </text>
                    ))}
                    {n.hidden > 0 ? (
                      <text
                        x={10}
                        y={
                          CARD_HEADER +
                          3 +
                          n.steps.length * STEP_ROW +
                          STEP_ROW / 2
                        }
                        dominantBaseline="central"
                        className="fill-muted-foreground text-xs"
                      >
                        {t('definitionGraph.moreSteps', { count: n.hidden })}
                      </text>
                    ) : null}
                    {editing ? (
                      <circle
                        cx={CARD_WIDTH}
                        cy={CARD_HEADER / 2}
                        r={6}
                        aria-hidden="true"
                        data-handle={n.id}
                        className="cursor-crosshair touch-none fill-card stroke-primary stroke-2"
                        onPointerDown={(e) => {
                          e.preventDefault()
                          e.currentTarget.releasePointerCapture?.(e.pointerId)
                          setDrag({ from: n.id, ...point(e) })
                        }}
                        onClick={(e) => e.stopPropagation()}
                      />
                    ) : null}
                  </g>
                )
              })}
              {drag && dragFrom ? (
                <line
                  x1={dragFrom.x + CARD_WIDTH}
                  y1={dragFrom.y + CARD_HEADER / 2}
                  x2={drag.x}
                  y2={drag.y}
                  aria-hidden="true"
                  className="pointer-events-none stroke-primary stroke-2"
                />
              ) : null}
            </svg>
          </div>
          {current ? (
            <JobPanel
              key={current.key}
              node={current}
              jobs={jobs}
              stages={last?.stages ?? []}
              pending={edits.pending}
              notifyChannels={notifyChannels}
              servers={servers.data}
              serversFailed={servers.isError}
              onOp={(op) => edits.apply(op)}
              onRename={(to) =>
                edits.apply({ op: 'rename_job', job: current.key, to }, () =>
                  setSelected(to),
                )
              }
              onRemove={() => setDoomed(current.key)}
              onClose={() => {
                setSelected('')
                focusJob(current.key)
              }}
            />
          ) : null}
        </div>
      )}
      <ConfirmDialog
        open={doomed !== ''}
        onOpenChange={(open) => {
          if (!open) {
            setDoomed('')
          }
        }}
        title={t('designer.removeTitle', { name: doomed })}
        description={t('designer.removeBody')}
        confirmLabel={t('designer.removeJob')}
        tone="destructive"
        onConfirm={() => {
          edits.apply({ op: 'remove_job', job: doomed }, () => setSelected(''))
          setDoomed('')
        }}
      />
    </section>
  )
}

// ref: ba8a91fb0061
