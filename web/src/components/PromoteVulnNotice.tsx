import { useTranslation } from 'react-i18next'
import type { PromoteVuln } from '../types/promote'

// Severity counts of the image's latest scan; a refusal shows as a blocker with the force box, a hold as one more sentence.
export function PromoteVulnNotice({ vuln }: { vuln: PromoteVuln }) {
  const { t } = useTranslation('environments')
  return (
    <p className="text-xs text-muted-foreground">
      {t('promoteVuln.summary', {
        critical: vuln.counts.critical,
        high: vuln.counts.high,
        medium: vuln.counts.medium,
        low: vuln.counts.low,
      })}
      {vuln.held ? ` ${t('promoteVuln.held')}` : ''}
    </p>
  )
}

// ref: 9ac332e31019
