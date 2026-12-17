import { TONE } from '@/components/kit/tone'
import type { CanvasHealth } from './infraCanvasLayout'

export const HEALTH_DOT: Record<CanvasHealth, string> = {
  healthy: TONE.success.solid,
  deploying: `${TONE.warning.solid} motion-safe:animate-pulse`,
  failed: TONE.danger.solid,
  idle: TONE.neutral.solid,
  asleep: TONE.neutral.solid,
}

export const HEALTH_TEXT: Record<CanvasHealth, string> = {
  healthy: TONE.success.text,
  deploying: TONE.warning.text,
  failed: TONE.danger.text,
  idle: 'text-muted-foreground',
  asleep: 'text-muted-foreground',
}

// ref: 4742b22083b7
