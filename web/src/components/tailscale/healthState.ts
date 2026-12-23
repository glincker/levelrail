import type { TailscaleStatus } from '../../queries/tailscale'

export type HealthState =
  'off' | 'paused' | 'host' | 'connected' | 'connecting' | 'degraded' | 'error'

export function healthState(s: TailscaleStatus): HealthState {
  if (s.mode === 'host') return 'host'
  if (!s.enabled) return s.key_saved ? 'paused' : 'off'
  return s.status === 'disconnected' ? 'connecting' : s.status
}
