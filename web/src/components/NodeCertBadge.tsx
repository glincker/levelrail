import { useTranslation } from 'react-i18next'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import type { VariantProps } from 'class-variance-authority'
import type {
  NodeAgentResource,
  NodeCertResource,
  NodeCertState,
} from '../types/nodeCert'
import { formatDateTime } from '@/lib/formatDate'

const CERT_VARIANT: Record<
  NodeCertState,
  VariantProps<typeof badgeVariants>['variant']
> = {
  ok: 'outline',
  expiring: 'warning',
  critical: 'destructive',
  expired: 'destructive',
  revoked: 'destructive',
  unknown: 'muted',
}

// showOk=false hides a healthy certificate where only problems matter.
export function NodeCertBadge({
  cert,
  showOk = true,
}: {
  cert?: NodeCertResource
  showOk?: boolean
}) {
  const { t } = useTranslation('nodeFailures')
  if (!cert || (cert.state === 'ok' && !showOk)) {
    return null
  }
  const days = cert.days_remaining ?? 0
  const label =
    cert.state === 'expired' ||
    cert.state === 'revoked' ||
    cert.state === 'unknown'
      ? t(`certBadge.${cert.state}`)
      : days < 1
        ? t('certBadge.today')
        : t('certBadge.days', { count: days })
  return (
    <Badge
      variant={CERT_VARIANT[cert.state]}
      title={cert.not_after ? formatDateTime(new Date(cert.not_after)) : ''}
    >
      {label}
    </Badge>
  )
}

export function AgentOutdatedBadge({ agent }: { agent?: NodeAgentResource }) {
  const { t } = useTranslation('nodeFailures')
  if (!agent?.outdated) {
    return null
  }
  return (
    <Badge
      variant="warning"
      title={t('certBadge.agentMinimum', { version: agent.min_version ?? '' })}
    >
      {agent.version
        ? t('certBadge.agentOutdated', { version: agent.version })
        : t('certBadge.agentOutdatedUnknown')}
    </Badge>
  )
}
