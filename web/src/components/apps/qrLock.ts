import type { UrlReachability } from '../../lib/urlReachability'

/** Why there is no scannable address, as an appOverview status.qr.locked key. */
export function qrLockKey(
  reach: UrlReachability,
): 'local_only' | 'waiting_dns' | 'down' | 'unknown' {
  return reach.state === 'reachable' || reach.state === 'asleep'
    ? 'unknown'
    : reach.state
}

// ref: a3eebd220c81
