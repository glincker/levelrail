import type { ProjectTopologyNode } from '../types/projectTopology'
import { healthOf } from './infraCanvasLayout'

// When most cards fail, a red outline on each hides the signal, so the outline goes quiet.
export const FAIL_DENSE_RATIO = Number(
  import.meta.env.VITE_CANVAS_FAIL_DENSE_RATIO ?? 0.5,
)

export function failDense(
  failed: number,
  visible: number,
  ratio = FAIL_DENSE_RATIO,
): boolean {
  return visible > 0 && failed / visible > ratio
}

// Hosts and ingress carry no status, so only nodes that report one count.
export function failDenseNodes(
  nodes: readonly ProjectTopologyNode[],
  ratio = FAIL_DENSE_RATIO,
): boolean {
  const reporting = nodes.filter((n) => n.status)
  const failed = reporting.filter((n) => healthOf(n) === 'failed').length
  return failDense(failed, reporting.length, ratio)
}

// ref: 06016ffb9e95
