import type { PipelineDefinitionGraphData } from '../types/pipelines'
import { assignDepths } from './pipelineGraph'

export const CARD_WIDTH = 220
export const CARD_GAP_X = 48
export const CARD_GAP_Y = 14
export const CARD_HEADER = 30
export const STEP_ROW = 18
export const STAGE_BAND = 24
export const DESIGN_PADDING = 8
export const MAX_STEPS = 6

export interface DesignNode {
  id: string
  name: string
  stage?: string
  needs: string[]
  waitsFor: string[]
  steps: string[]
  hidden: number
  column: number
  x: number
  y: number
  height: number
  members: { key: string; y: number; height: number }[]
}

export interface DesignStage {
  name: string
  x: number
  width: number
}

export interface DesignLayout {
  nodes: DesignNode[]
  stages: DesignStage[]
  edges: { from: string; to: string; path: string }[]
  width: number
  height: number
}

// Mirrors the engine (implicitNeeds): a job also waits for every job of an
// earlier stage, so the columns match the order a run would take.
export function effectiveNeeds(
  graph: PipelineDefinitionGraphData,
): Map<string, string[]> {
  const rank = (stage?: string) => (stage ? graph.stages.indexOf(stage) : -1)
  return new Map(
    graph.nodes.map((n) => {
      const mine = rank(n.stage)
      const earlier =
        mine > 0
          ? graph.nodes.filter((o) => {
              const r = rank(o.stage)
              return r >= 0 && r < mine
            })
          : []
      return [n.key, [...new Set([...n.needs, ...earlier.map((o) => o.key)])]]
    }),
  )
}

function curve(x1: number, y1: number, x2: number, y2: number): string {
  const dx = Math.max(24, (x2 - x1) / 2)
  return `M ${x1} ${y1} C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`
}

export function layoutDesign(graph: PipelineDefinitionGraphData): DesignLayout {
  const waits = effectiveNeeds(graph)
  const depths = assignDepths(waits)
  const staged = graph.nodes.some((n) => graph.stages.includes(n.stage ?? ''))
  const top = DESIGN_PADDING + (staged ? STAGE_BAND : 0)

  const columnY = new Map<number, number>()
  const nodes = graph.nodes.map((n): DesignNode => {
    const column = depths.get(n.key) ?? 0
    const hidden = Math.max(0, n.steps.length - MAX_STEPS)
    const steps = n.steps.slice(0, MAX_STEPS)
    const rows = steps.length + (hidden > 0 ? 1 : 0)
    const height = CARD_HEADER + rows * STEP_ROW + 6
    const y = columnY.get(column) ?? top
    columnY.set(column, y + height + CARD_GAP_Y)
    return {
      id: n.key,
      name: n.name,
      stage: n.stage,
      needs: n.needs,
      waitsFor: waits.get(n.key) ?? [],
      steps,
      hidden,
      column,
      x: DESIGN_PADDING + column * (CARD_WIDTH + CARD_GAP_X),
      y,
      height,
      members: [{ key: n.key, y: 0, height }],
    }
  })

  const stages = graph.stages.flatMap((name): DesignStage[] => {
    const xs = nodes.filter((n) => n.stage === name).map((n) => n.x)
    if (xs.length === 0) {
      return []
    }
    const x = Math.min(...xs)
    return [{ name, x, width: Math.max(...xs) + CARD_WIDTH - x }]
  })

  const byId = new Map(nodes.map((n) => [n.id, n]))
  const edges = nodes.flatMap((to) =>
    to.needs.flatMap((id) => {
      const from = byId.get(id)
      if (!from) {
        return []
      }
      const path = curve(
        from.x + CARD_WIDTH,
        from.y + CARD_HEADER / 2,
        to.x,
        to.y + CARD_HEADER / 2,
      )
      return [{ from: id, to: to.id, path }]
    }),
  )

  return {
    nodes,
    stages,
    edges,
    width:
      nodes.reduce((m, n) => Math.max(m, n.x + CARD_WIDTH), 0) + DESIGN_PADDING,
    height:
      nodes.reduce((m, n) => Math.max(m, n.y + n.height), 0) + DESIGN_PADDING,
  }
}

// The 1-based line where a job is declared under jobs:, or 0 when the key was
// generated (templates) and has no line of its own.
export function jobLine(yaml: string, key: string): number {
  const lines = yaml.split('\n')
  const start = lines.findIndex((l) => /^jobs\s*:/.test(l))
  if (start < 0) {
    return 0
  }
  let indent = 0
  for (let i = start + 1; i < lines.length; i++) {
    const m = /^( +)["']?([^"':#]+)["']?\s*:/.exec(lines[i] ?? '')
    if (!m) {
      continue
    }
    indent ||= (m[1] ?? '').length
    if ((m[1] ?? '').length === indent && m[2]?.trim() === key) {
      return i + 1
    }
  }
  return 0
}

// ref: 797755c6d989
