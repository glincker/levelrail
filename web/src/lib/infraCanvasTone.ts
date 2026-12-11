import type { CanvasHealth } from './infraCanvasLayout'

export const HEALTH_DOT: Record<CanvasHealth, string> = {
  healthy: 'bg-green-500 dark:bg-green-400',
  deploying: 'bg-amber-500 motion-safe:animate-pulse',
  failed: 'bg-destructive',
  idle: 'bg-muted-foreground/40',
  asleep: 'bg-muted-foreground/40',
}

export const HEALTH_TEXT: Record<CanvasHealth, string> = {
  healthy: 'text-green-600 dark:text-green-400',
  deploying: 'text-amber-600 dark:text-amber-400',
  failed: 'text-destructive',
  idle: 'text-muted-foreground',
  asleep: 'text-muted-foreground',
}

// ref: 4742b22083b7
