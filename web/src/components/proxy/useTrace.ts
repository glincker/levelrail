// State lives above the map so the picture and the step list stay in step.
import { useState } from 'react'
import { usePolicyPreview } from '../../queries/domainPolicies'
import {
  matchRoute,
  targetId,
  traceDestination,
  type RouteRow,
  type TraceDestination,
} from './proxyModel'

export interface Trace {
  row: RouteRow | null
  host: string
  path: string
  method: string
}

export function useTrace(rows: RouteRow[]) {
  const [trace, setTrace] = useState<Trace | null>(null)
  const row = trace?.row ?? null
  const app = row?.type === 'app' ? row.app : ''
  const preview = usePolicyPreview(
    app,
    row?.domain ?? '',
    trace && app
      ? { policy: {}, method: trace.method, path: trace.path }
      : null,
  )
  let destination: TraceDestination | null = null
  if (row && row.type !== 'app') {
    destination = { kind: 'target', id: targetId(row), label: row.target }
  } else if (row && preview.data && !preview.isPlaceholderData) {
    destination = traceDestination(preview.data.steps, row)
  }
  return {
    trace,
    preview,
    destination,
    run: (host: string, path: string, method: string) =>
      setTrace({ row: matchRoute(rows, host), host, path, method }),
    clear: () => setTrace(null),
  }
}

// ref: a31f52dc71e3
