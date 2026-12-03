import type { Tone } from '@/components/kit/tone'
import type { UpdateStatus } from '../queries/updates'
import { behindWarnThreshold, releasesBehind } from './updateBehind'

// The API has no security flag yet; this shows it as soon as the field exists.
export type UpdateInfo = UpdateStatus & { security_update?: boolean }

// A warning stays in the status strip; neutral releases are a quiet notice.
export function updateTone(info: UpdateInfo): Tone {
  if (info.security_update === true) return 'warning'
  const behind = releasesBehind(info.current_version, info.latest_version ?? '')
  return behind !== null && behind >= behindWarnThreshold()
    ? 'warning'
    : 'neutral'
}

// Only https release links are trusted as an href; anything else falls back to the in-app page.
export function safeReleaseUrl(raw: string | null | undefined): string | null {
  if (!raw) return null
  try {
    const u = new URL(raw)
    return u.protocol === 'https:' ? u.href : null
  } catch {
    return null
  }
}

// ref: 3ecd364484f1
