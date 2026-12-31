// GET /api/v1/databases/{name}/redis/usage: an on demand sample of database 0.

import { useQuery } from '@tanstack/react-query'
import { databaseKeys } from './databases'
import { apiRequest } from '../lib/apiRequest'

export interface RedisUsageKey {
  key: string
  type: string
  bytes: number
  ttl_seconds: number
}

export interface RedisUsage {
  database: string
  engine: string
  checked_at: string
  can_fix: boolean
  sample: {
    keys_scanned: number
    /** -1 when unknown. */
    keys_total: number
    complete: boolean
    stopped_by?: 'key_limit' | 'time_limit'
    max_keys: number
    timeout_ms: number
    duration_ms: number
    measured_bytes: number
    unmeasured: number
  }
  /** max_bytes 0 means no limit. */
  memory: { used_bytes: number; max_bytes: number; policy: string }
  prefixes: {
    prefix: string
    keys: number
    bytes: number
    no_expiry: number
  }[]
  other_prefixes: number
  other_keys: number
  other_bytes: number
  biggest: RedisUsageKey[]
  no_expiry: { keys: number; bytes: number; largest: RedisUsageKey[] }
  advice: { suggested_policy?: string; reason: string }
}

/** Loads only when the caller calls refetch: the scan can take a while. */
export function useRedisUsage(name: string) {
  return useQuery({
    queryKey: [...databaseKeys.detail(name), 'redis-usage'],
    queryFn: ({ signal }) =>
      apiRequest<RedisUsage>(
        `/api/v1/databases/${encodeURIComponent(name)}/redis/usage`,
        { fallbackMessage: 'memory report failed', signal },
      ),
    enabled: false,
    retry: false,
  })
}

// ref: 8d5121a78e81
