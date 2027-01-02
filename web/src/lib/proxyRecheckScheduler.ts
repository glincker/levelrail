import type { QueryClient } from '@tanstack/react-query'
import {
  proxyIntegrationKeys,
  verifyProxyRoutes,
} from '../queries/proxyIntegration'
import { recheckDelayMs } from './proxyIntegration'

interface Target {
  until: number
  attempt: number
  watchers: number
}

// One scheduler per query client: however many domain rows are waiting, there
// is one timer and at most one verify request in flight.
function createScheduler(queryClient: QueryClient) {
  const targets = new Map<string, Target>()
  let timer: ReturnType<typeof setTimeout> | undefined
  let busy = false

  const due = () =>
    [...targets].filter(([, t]) => t.watchers > 0 && t.until > Date.now())

  const schedule = () => {
    const waiting = due()
    if (waiting.length === 0) {
      clearTimeout(timer)
      timer = undefined
      return
    }
    if (timer !== undefined || busy) return
    const attempt = Math.min(...waiting.map(([, t]) => t.attempt))
    timer = setTimeout(() => void run(), recheckDelayMs(attempt))
  }

  const run = async () => {
    timer = undefined
    const waiting = due()
    const [first] = waiting
    if (!first) return
    for (const [, target] of waiting) target.attempt += 1
    busy = true
    try {
      const data = await verifyProxyRoutes(
        waiting.length === 1 ? first[0] : undefined,
      )
      await queryClient.cancelQueries({ queryKey: proxyIntegrationKeys.all })
      queryClient.setQueryData(proxyIntegrationKeys.all, data)
    } catch {
      // A background recheck stays quiet: reload so the query shows the state.
      void queryClient.invalidateQueries({ queryKey: proxyIntegrationKeys.all })
    } finally {
      busy = false
      schedule()
    }
  }

  return {
    // Returns the function that stops watching the domain.
    watch(domain: string, until: number): () => void {
      const known = targets.get(domain)
      const target =
        known?.until === until ? known : { until, attempt: 0, watchers: 0 }
      target.watchers += 1
      targets.set(domain, target)
      // A new domain must not wait out an older one's long backoff.
      if (target !== known) {
        clearTimeout(timer)
        timer = undefined
      }
      schedule()
      return () => {
        target.watchers -= 1
        schedule()
      }
    },
  }
}

const schedulers = new WeakMap<
  QueryClient,
  ReturnType<typeof createScheduler>
>()

export function proxyRecheckScheduler(queryClient: QueryClient) {
  let scheduler = schedulers.get(queryClient)
  if (!scheduler) {
    scheduler = createScheduler(queryClient)
    schedulers.set(queryClient, scheduler)
  }
  return scheduler
}

// ref: 81fb2b9299cb
