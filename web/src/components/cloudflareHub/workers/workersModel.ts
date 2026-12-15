import type { TFunction } from 'i18next'
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'
import {
  isAlreadyActive,
  isDeploymentGone,
  isNotProduction,
  isServerError,
  type Deployment,
} from '../../../queries/cloudflareWorkers'

export type StatusTone = 'success' | 'danger' | 'warning' | 'muted'

const TONES: Record<string, StatusTone> = {
  success: 'success',
  active: 'success',
  failure: 'danger',
  failed: 'danger',
  canceled: 'muted',
  building: 'warning',
  queued: 'warning',
  deploying: 'warning',
  initialize: 'warning',
}

export const statusTone = (status: string | undefined): StatusTone =>
  TONES[status ?? ''] ?? 'muted'

export const DOT_CLASS: Record<StatusTone, string> = {
  success: 'bg-tone-success-solid',
  danger: 'bg-tone-danger-solid',
  warning: 'bg-tone-warning-solid',
  muted: 'bg-muted-foreground',
}

export const shortId = (id: string) => id.slice(0, 8)

// Authors and branches come from different sources; show whichever the row has.
export const deploymentWho = (d: Deployment) => d.author ?? d.branch ?? ''
export const deploymentWhat = (d: Deployment) => d.message ?? d.commit ?? ''

export function workersErrorMessage(
  e: unknown,
  t: TFunction<'cloudflareHub'>,
): string {
  if (isAlreadyActive(e)) return t('workers.err.alreadyActive')
  if (isNotProduction(e)) return t('workers.err.notProduction')
  if (isDeploymentGone(e)) return t('workers.err.gone')
  if (isServerError(e)) return t('workers.err.server')
  return hubStepUpMessage(e, t)
}

// ref: a4e05659ce0f
