import type { BenchmarkGroup, BenchmarkResult } from '../queries/benchmarks'

export const GROUP_ORDER: BenchmarkGroup[] = [
  'failover',
  'deploy',
  'rollout',
  'throughput',
]

export function formatMetric(name: string, value: number | null): string {
  if (value === null) return 'n/a'
  const text = Number.isInteger(value)
    ? String(value)
    : value.toFixed(Math.abs(value) < 10 ? 2 : 1)
  if (name.endsWith('_ms')) return `${text} ms`
  if (name.endsWith('rps')) return `${text} req/s`
  return text
}

export function formatPct(value: number | null): string {
  if (value === null) return 'n/a'
  const sign = value > 0 ? '+' : ''
  return `${sign}${value.toFixed(1)}%`
}

export function shortCommit(commit: string, dirty: boolean): string {
  const short = commit.length > 10 ? commit.slice(0, 10) : commit
  return dirty ? `${short} +dirty` : short
}

export function metricKeys(results: BenchmarkResult[]): string[] {
  const set = new Set<string>()
  for (const r of results) {
    for (const k of Object.keys(r.metrics ?? {})) set.add(k)
  }
  return [...set].sort()
}

export interface StepPoint {
  step: number
  rps: number
  p50?: number
  p95?: number
  p99?: number
}

export type StepKind = 'concurrency' | 'rate'

const STEP_SERIES: Record<string, { prefix: string; kind: StepKind }> = {
  'ingress-concurrency': { prefix: 'c', kind: 'concurrency' },
  'ingress-steady': { prefix: 'step', kind: 'rate' },
}

export function stepSeries(
  result: BenchmarkResult | undefined,
): { kind: StepKind; points: StepPoint[] } | null {
  const spec = result ? STEP_SERIES[result.scenario] : undefined
  if (!spec) return null
  const metrics = result?.metrics ?? {}
  const pattern = new RegExp(`^${spec.prefix}(\\d+)_rps$`)
  const points: StepPoint[] = []
  for (const [key, rps] of Object.entries(metrics)) {
    const step = pattern.exec(key)?.[1]
    if (!step) continue
    const base = `${spec.prefix}${step}_`
    points.push({
      step: Number(step),
      rps,
      p50: metrics[`${base}p50_ms`],
      p95: metrics[`${base}p95_ms`],
      p99: metrics[`${base}p99_ms`],
    })
  }
  if (points.length === 0) return null
  return { kind: spec.kind, points: points.sort((a, b) => a.step - b.step) }
}

export function resultsByGroup(
  results: BenchmarkResult[],
  groups: Record<string, BenchmarkGroup>,
): Map<BenchmarkGroup, BenchmarkResult[]> {
  const out = new Map<BenchmarkGroup, BenchmarkResult[]>()
  for (const g of GROUP_ORDER) out.set(g, [])
  for (const r of results) {
    out.get(groups[r.scenario] ?? 'failover')?.push(r)
  }
  return out
}

export function orderedPair<T extends { generated_at: string }>(
  a: T,
  b: T,
): [base: T, head: T] {
  return Date.parse(a.generated_at) <= Date.parse(b.generated_at)
    ? [a, b]
    : [b, a]
}
