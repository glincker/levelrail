import type {
  PreviewEnvironment,
  PreviewEnvironmentStatus,
} from '../types/previewEnvironment'

// The one state shown for a preview: the server's `state`, or the status when it is not live.
export type PreviewState =
  | PreviewEnvironmentStatus
  | 'running'
  | 'not_running'
  | 'asleep'
  | 'stopped'
  | 'expiring'
  | 'removal_failed'

const STATES: ReadonlySet<string> = new Set<PreviewState>([
  'deploying',
  'active',
  'failed',
  'awaiting_approval',
  'limit_reached',
  'removing',
  'running',
  'not_running',
  'asleep',
  'stopped',
  'expiring',
  'removal_failed',
])

function isPreviewState(value: string | undefined): value is PreviewState {
  return value !== undefined && STATES.has(value)
}

// An older server sends no state and a newer one may send an unknown word.
export function previewStateOf(p: PreviewEnvironment): PreviewState {
  if (isPreviewState(p.state)) return p.state
  return p.status === 'active' && p.stopped ? 'stopped' : p.status
}

// ref: 6e4a3fdc6822
