import type { InstaboxBox } from '../../queries/instabox'

const MS_PER_MINUTE = 60_000

/** Null when the box has no usable expiry (the server sends a zero date). */
export function lifetime(box: InstaboxBox, now: number) {
  const end = Date.parse(box.delete_at)
  if (!(end > 0)) return null
  const start = Date.parse(box.created_at)
  const left = Math.max(0, end - now)
  const total = end - start
  return {
    minutes: Math.floor(left / MS_PER_MINUTE),
    percent: start > 0 && total > 0 ? Math.min(100, (left / total) * 100) : 0,
  }
}

/** True while a live box has less than the server's threshold left. */
export function snapshotDue(
  life: ReturnType<typeof lifetime>,
  thresholdSecs: number | undefined,
): boolean {
  if (!life || !thresholdSecs || life.minutes === 0) return false
  return life.minutes * 60 < thresholdSecs
}

type Translate = (key: string, values?: Record<string, unknown>) => string

export function lifetimeLabel(
  life: ReturnType<typeof lifetime>,
  t: Translate,
): string {
  if (!life) return ''
  if (life.minutes === 0) return t('expired')
  const hours = Math.floor(life.minutes / 60)
  return hours >= 1
    ? t('left.hours', { hours, minutes: life.minutes % 60 })
    : t('left.minutes', { minutes: life.minutes })
}

/** When the next box that counts toward the limit is deleted, if known. */
export function nextDeletion(boxes: InstaboxBox[]): string | null {
  const due = boxes
    .filter((b) => b.managed && Date.parse(b.delete_at) > 0)
    .sort((a, b) => Date.parse(a.delete_at) - Date.parse(b.delete_at))
  return due[0]?.delete_at ?? null
}

// ref: 9d988251067c
