import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  FingerprintPatternGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import type { DeployAttempt } from '../types/deployAttempt'
import { shortDigest } from '../lib/imageDigest'

// Digest reasons that mean the registry was not consulted for this deploy.
const DEGRADED_REASONS = new Set(['PullFailedUsingCached', 'Unresolved'])

const REASON_HINTS = [
  'Resolved',
  'AlreadyPinned',
  'LocalBuild',
  'PullFailedUsingCached',
  'Unresolved',
] as const

export function DigestChip({
  digest,
  reason,
}: {
  digest?: string
  reason?: string
}) {
  const { t } = useTranslation('deploys')
  if (!digest && !reason) return null
  const degraded = reason ? DEGRADED_REASONS.has(reason) : false
  const known = REASON_HINTS.find((r) => r === reason)
  const hint = [digest, known ? t(`digestChip.hint.${known}`) : reason]
    .filter(Boolean)
    .join('\n')
  return (
    <Badge
      variant={degraded ? 'warning' : 'outline'}
      className="shrink-0 font-mono"
      title={hint}
    >
      {degraded ? (
        <TriangleAlertGlassIcon className="size-6 text-tone-warning" />
      ) : (
        <FingerprintPatternGlassIcon className="size-4.5" />
      )}
      {digest ? shortDigest(digest) : t('digestChip.noDigest')}
      {degraded ? (
        <span className="font-sans">
          {reason === 'Unresolved'
            ? t('digestChip.unresolved')
            : t('digestChip.cached')}
        </span>
      ) : null}
    </Badge>
  )
}

// RolloutChip shows what the application controller last saw running.
export function RolloutChip({ attempt }: { attempt: DeployAttempt }) {
  const { t } = useTranslation('deploys')
  if (attempt.rollout_state === 'serving') {
    return (
      <Badge
        variant="success"
        className="shrink-0"
        title={attempt.running_image_id}
      >
        <CircleCheckGlassIcon className="size-4.5 text-tone-success" />
        {t('digestChip.serving')}
      </Badge>
    )
  }
  if (attempt.rollout_state === 'mismatch') {
    return (
      <Badge
        variant="destructive"
        className="shrink-0"
        title={t('digestChip.runningInstead', {
          id: attempt.running_image_id ?? t('digestChip.unknown'),
        })}
      >
        <TriangleAlertGlassIcon className="size-6 text-tone-warning" />
        {t('digestChip.mismatch')}
      </Badge>
    )
  }
  return null
}
