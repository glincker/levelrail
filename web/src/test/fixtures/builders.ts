import type { Builder } from '../../queries/builders'

const BASE: Builder = {
  id: 'bld_base',
  name: 'builder',
  status: 'ready',
  paused: false,
  tier: 'personal',
  os: 'linux',
  arch: 'amd64',
  agent_version: '1.8.0',
  cpu_cores: 8,
  pressure: 'ok',
  slots_used: 0,
  slots_total: 2,
  active_builds: 0,
  waiting: 0,
  accepts_app_workloads: false,
  labels: null,
  recent_builds: 0,
  recent_failed: 0,
  avg_build_ms: 0,
}

// Typed fixtures for tests and the design preview: one builder per visual state.
export const BUILDER_FIXTURES: readonly Builder[] = [
  {
    ...BASE,
    id: 'bld_mac',
    name: 'mac-studio',
    status: 'busy',
    os: 'darwin',
    arch: 'arm64',
    pressure: 'warn',
    slots_used: 1,
    active_builds: 1,
    recent_builds: 12,
    avg_build_ms: 65000,
    last_seen_at: '2026-12-19T10:00:00Z',
    last_build_at: '2026-12-19T09:58:00Z',
  },
  {
    ...BASE,
    id: 'bld_linux',
    name: 'spare-nuc',
    status: 'ready',
    last_seen_at: '2026-12-19T10:00:00Z',
  },
  {
    ...BASE,
    id: 'bld_off',
    name: 'old-laptop',
    status: 'offline',
    pressure: 'unknown',
    arch: 'arm64',
  },
]
