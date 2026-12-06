// GET /api/v1/apps-deploy-attempts: per app queries keep their own cache keys,
// and the reads asked for in the same tick share one request.

import type { DeployAttempt } from '../types/deployAttempt'
import { ApiError, readErrorMessage } from '../lib/apiError'

// Mirrors deployAttemptBatchMax in internal/api/deploy_attempts_batch.go.
const BATCH_MAX = 50

interface Waiter {
  resolve: (attempts: DeployAttempt[]) => void
  reject: (error: unknown) => void
}

let queued = new Map<string, Waiter[]>()

async function fetchBatch(
  names: string[],
): Promise<Record<string, DeployAttempt[]>> {
  const res = await fetch(
    `/api/v1/apps-deploy-attempts?names=${names.map(encodeURIComponent).join(',')}`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch deploy attempts failed: ${String(res.status)}`,
      ),
    )
  }
  return ((await res.json()) as { apps: Record<string, DeployAttempt[]> }).apps
}

async function send(names: string[], waiting: Map<string, Waiter[]>) {
  try {
    const apps = await fetchBatch(names)
    for (const name of names) {
      const attempts = apps[name]
      for (const w of waiting.get(name) ?? []) {
        // Left out means unknown or unreadable, the per app route's 404.
        if (attempts) w.resolve(attempts)
        else w.reject(new ApiError(404, 'app not found'))
      }
    }
  } catch (error) {
    for (const name of names) {
      for (const w of waiting.get(name) ?? []) w.reject(error)
    }
  }
}

function flush() {
  const waiting = queued
  queued = new Map()
  const names = [...waiting.keys()].sort()
  for (let i = 0; i < names.length; i += BATCH_MAX) {
    void send(names.slice(i, i + BATCH_MAX), waiting)
  }
}

export function fetchDeployAttemptsCoalesced(
  name: string,
): Promise<DeployAttempt[]> {
  return new Promise((resolve, reject) => {
    if (queued.size === 0) setTimeout(flush, 0)
    queued.set(name, [...(queued.get(name) ?? []), { resolve, reject }])
  })
}

// ref: 676edc74563d
