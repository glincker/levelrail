import type { TFunction } from 'i18next'
import { cn } from '@/lib/utils'
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'
import { hasCode } from '../../../queries/cloudflareApi'
import { isForbidden, isServerError } from '../../../queries/cloudflareR2'

export const LOCATIONS = ['wnam', 'enam', 'weur', 'eeur', 'apac', 'oc'] as const
export const STORAGE_CLASSES = ['Standard', 'InfrequentAccess'] as const

const NAME_RE = /^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$/

export type NameProblem = 'short' | 'long' | 'chars' | 'edge' | null

// R2 naming: 3 to 63 chars, lowercase letters, digits and hyphens, no hyphen at either end.
export function bucketNameProblem(name: string): NameProblem {
  if (name.length < 3) return 'short'
  if (name.length > 63) return 'long'
  if (!/^[a-z0-9-]+$/.test(name)) return 'chars'
  return NAME_RE.test(name) ? null : 'edge'
}

// A bucket name derived from the host keeps the first create to one click.
export function defaultBucketName(host: string): string {
  const label = host
    .split('.')[0]
    ?.toLowerCase()
    .replace(/[^a-z0-9-]/g, '')
  return label && label !== 'localhost' ? `levelrail-${label}` : 'levelrail'
}

export function usagePercent(value: number | null, max: number): number {
  if (value === null || max <= 0) return 0
  return Math.min(100, Math.round((value / max) * 100))
}

export function r2ErrorMessage(
  e: unknown,
  t: TFunction<'cloudflareHub'>,
): string {
  if (hasCode(e, 'invalid_bucket_name')) return t('r2.err.invalidName')
  if (hasCode(e, 'bucket_exists')) return t('r2.err.exists')
  if (hasCode(e, 'bucket_not_empty')) return t('r2.err.notEmpty')
  if (hasCode(e, 'bucket_in_use')) return t('r2.err.inUse')
  if (hasCode(e, 'target_exists')) return t('r2.err.targetExists')
  if (isForbidden(e)) return t('r2.err.forbidden')
  if (isServerError(e)) return t('r2.err.server')
  return hubStepUpMessage(e, t)
}

export const chipClass = (on: boolean) =>
  cn(
    'inline-flex h-7 items-center rounded-glinr-pill px-3 text-xs font-medium transition-colors motion-reduce:transition-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
    on
      ? 'bg-foreground text-background'
      : 'bg-muted text-muted-foreground hover:text-foreground',
  )

// ref: 7bfe7030ef64
