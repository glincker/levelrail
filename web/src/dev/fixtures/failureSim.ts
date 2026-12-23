import type { FailureSimulation } from '../../types/placementDecision'
import type { ScenarioData } from './scenarios'

// DEV only: apps move to the first healthy survivor, databases stay with their data.
export function failureSim(
  data: ScenarioData,
  node: string | null,
  zone: string | null,
): FailureSimulation {
  const nodes = data.nodes.map((n) => n.node)
  const lost = nodes.filter((n) => n.id === node || (zone && n.zone === zone))
  const ids = new Set(lost.map((n) => n.id))
  const target = nodes.find(
    (n) => !ids.has(n.id) && n.status === 'online' && n.schedulable,
  )
  const on = (list: { name: string; node_id?: string }[], stateful: boolean) =>
    list
      .filter((w) => ids.has(w.node_id ?? ''))
      .map((w) => ({
        name: w.name,
        from_node_id: w.node_id,
        ...(stateful || !target
          ? { unplaced: stateful ? 'its data is on this server' : 'no room' }
          : { node_id: target.id, node_name: target.name }),
      }))
  const placed = [...on(data.apps, false), ...on(data.databases, true)]
  return {
    lost_node_ids: [...ids],
    displaced: placed.length,
    unplaced: placed.filter((p) => 'unplaced' in p).length,
    placed,
    zones: [],
  }
}

// ref: 4be49b598b4f
