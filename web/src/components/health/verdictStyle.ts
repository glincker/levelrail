import type { Tone } from '../kit/tone'
import type { VerdictState } from '../../lib/healthVerdict'

// Asleep and stopped are deliberate, so they stay neutral.
export const VERDICT_TONE: Record<VerdictState, Tone> = {
  asleep: 'neutral',
  stopped: 'neutral',
  unknown: 'neutral',
  failing: 'danger',
  degraded: 'warning',
  healthy: 'success',
}

// ref: 328093f184d9
