import type { PipelineJob } from '../types/pipelines'

const GATE_KIND = 'environment-gate'
const GATE_PREFIX = 'Environment '

// The environment a job deploys to, read from its gate step, and whether the
// job is parked waiting for approval to enter it.
export function jobEnvironment(
  job: PipelineJob,
): { name: string; held: boolean } | null {
  const gate = job.steps.find((s) => s.kind === GATE_KIND)
  if (!gate) return null
  const name = gate.name.startsWith(GATE_PREFIX)
    ? gate.name.slice(GATE_PREFIX.length)
    : gate.name
  return { name, held: gate.status === 'waiting_approval' }
}

// ref: 33b829848953
