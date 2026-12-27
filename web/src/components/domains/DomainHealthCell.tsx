import { useTranslation } from 'react-i18next'
import { effectiveDomainCert } from '../../lib/certStatus'
import {
  TLS_BAR_DAYS,
  TLS_TONE_CLASS,
  tlsDaysText,
  tlsTone,
} from '../../lib/domainTls'
import { cn } from '../../lib/utils'
import type { CertificateStatus } from '../../queries/certificates'
import type { Domain } from '../../queries/domains'
import { DomainCertCell, DomainDnsCell } from '../DomainRow'
import { ShareBar } from '../kit/ShareBar'
import { DomainReachCell } from './DomainReachCell'
import { ReachCell } from './ReachCell'

// A covering certificate the list does not carry (SAN or wildcard) still has
// days left, so it must not read as "no certificate".
function DaysOnly({ daysLeft }: { daysLeft: number }) {
  const { t } = useTranslation('domains')
  const tone = tlsTone(daysLeft)
  const { key, count } = tlsDaysText(daysLeft)
  const label = t(key, { count })
  return (
    <div className="flex w-full min-w-0 flex-col gap-1">
      <span className={cn('text-xs', TLS_TONE_CLASS[tone])}>{label}</span>
      <ShareBar
        value={daysLeft}
        max={TLS_BAR_DAYS}
        tone={tone}
        label={label}
        className="max-w-40"
      />
    </div>
  )
}

/** DNS, reach and certificate for one row in a single cell. */
export function DomainHealthCell({
  domain,
  cert,
}: {
  domain: Domain
  cert?: CertificateStatus
}) {
  const daysOnly =
    !effectiveDomainCert(domain, cert) &&
    !domain.fallback &&
    !domain.acme_failure &&
    !domain.tls_owner
      ? domain.tls_days_left
      : undefined
  return (
    <div className="flex min-w-0 flex-col items-start gap-1">
      <div className="flex flex-wrap items-center gap-1">
        <DomainDnsCell domain={domain} />
        <ReachCell domain={domain} />
      </div>
      <DomainReachCell domain={domain} />
      {daysOnly === undefined ? (
        <DomainCertCell domain={domain} cert={cert} />
      ) : (
        <DaysOnly daysLeft={daysOnly} />
      )}
    </div>
  )
}
