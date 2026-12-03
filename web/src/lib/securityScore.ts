import type { Tone } from '@/components/kit/tone'

// Score cut-offs for the posture tile; the env seeds them until a server setting exists.
function cutoff(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isFinite(n) && n > 0 && n <= 100 ? n : fallback
}

export const SECURITY_SCORE_GOOD = cutoff(
  import.meta.env.VITE_SECURITY_SCORE_GOOD,
  80,
)
export const SECURITY_SCORE_WARN = cutoff(
  import.meta.env.VITE_SECURITY_SCORE_WARN,
  50,
)

export function securityTone(
  score: number,
  good = SECURITY_SCORE_GOOD,
  warn = SECURITY_SCORE_WARN,
): Tone {
  if (score >= good) return 'success'
  if (score >= warn) return 'warning'
  return 'danger'
}
