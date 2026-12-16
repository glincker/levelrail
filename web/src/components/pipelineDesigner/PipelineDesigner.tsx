import { useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  CARD_HEADER,
  CARD_WIDTH,
  layoutDesign,
  STAGE_BAND,
  STEP_ROW,
} from '../../lib/pipelineDesign'
import { neighborKey, type Direction } from '../../lib/pipelineGraph'
import { usePipelineDefinitionGraph } from '../../queries/pipelines'
import type { PipelineDefinitionGraphData } from '../../types/pipelines'

const ARROWS: Record<string, Direction> = {
  ArrowLeft: 'left',
  ArrowRight: 'right',
  ArrowUp: 'up',
  ArrowDown: 'down',
}

function clip(text: string, max: number): string {
  return text.length > max ? `${text.slice(0, max - 1)}…` : text
}

// Read only: the YAML stays the source of truth, so there is nothing to edit.
export default function PipelineDesigner({
  yaml,
  onSelectJob,
}: {
  yaml: string
  onSelectJob?: (key: string) => void
}) {
  const { t } = useTranslation('pipelines')
  const { data, error } = usePipelineDefinitionGraph(yaml)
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

  const onKeyDown = (e: KeyboardEvent<SVGGElement>, key: string) => {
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
    const next = neighborKey(layout, key, dir)
    Array.from(
      svgRef.current?.querySelectorAll<SVGGElement>('[data-job]') ?? [],
    )
      .find((el) => el.getAttribute('data-job') === next)
      ?.focus()
  }

  const linked = (e: { from: string; to: string }) =>
    e.from === selected || e.to === selected

  return (
    <section
      aria-label={t('definitionGraph.title')}
      className="flex min-w-0 flex-col gap-1.5 rounded-lg border border-border p-3"
    >
      <div>
        <h3 className="text-sm font-semibold text-foreground">
          {t('definitionGraph.title')}
        </h3>
        <p className="text-xs text-muted-foreground">
          {t('definitionGraph.description')}
          {layout && layout.stages.length > 1
            ? ` ${t('definitionGraph.stageOrder')}`
            : ''}
        </p>
      </div>
      {error && layout ? (
        <p role="status" className="text-xs text-tone-warning">
          {t('definitionGraph.stale')}
        </p>
      ) : null}
      {!layout || layout.nodes.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {error ? error.message : t('definitionGraph.empty')}
        </p>
      ) : (
        <div className="max-h-[24rem] overflow-auto rounded-md bg-muted/20">
          <svg
            ref={svgRef}
            width={layout.width}
            height={layout.height}
            role="group"
            aria-label={t('definitionGraph.canvas')}
            className="block"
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
                </g>
              )
            })}
          </svg>
        </div>
      )}
    </section>
  )
}

// ref: ba8a91fb0061
