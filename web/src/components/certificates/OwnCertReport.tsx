import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import type { OwnCertValidation } from '../../queries/tlsLibrary'
import { CertMessages } from './CertMessages'
import { formatDay } from './trustedCaDates'
import { wildcardFirst } from './ownCertNames'

function Row({
  label,
  tone,
  children,
}: {
  label: string
  tone?: 'success' | 'warning' | 'danger'
  children: React.ReactNode
}) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd
        className={cn(
          'break-all',
          tone === 'success' && 'text-tone-success',
          tone === 'warning' && 'text-tone-warning',
          tone === 'danger' && 'text-tone-danger',
        )}
      >
        {children}
      </dd>
    </>
  )
}

export function OwnCertReport({ result }: { result: OwnCertValidation }) {
  const { t, i18n } = useTranslation('ownCerts')
  const { report, impact } = result
  const errors = report.errors ?? []
  const warnings = report.warnings ?? []
  const names = wildcardFirst(report.sans ?? [])
  const covered = impact.newly_covered ?? []
  const shadowed = impact.shadowed_by_app_upload ?? []
  return (
    <div className="space-y-2">
      <CertMessages
        tone="danger"
        title={t('report.problems')}
        messages={errors}
      />
      <CertMessages
        tone="warning"
        title={t('report.warnings')}
        messages={warnings}
      />
      <dl
        role="status"
        className="grid max-h-56 grid-cols-[auto_1fr] gap-x-3 gap-y-1 overflow-y-auto rounded-md border border-border bg-muted/40 p-3 text-sm"
      >
        <Row
          label={t('report.key')}
          tone={report.key_matches ? 'success' : 'danger'}
        >
          {report.key_matches
            ? t('report.keyMatches')
            : t('report.keyMismatch')}
        </Row>
        <Row label={t('report.chain')}>
          {report.chain_reordered
            ? t('report.chainRepaired')
            : t('report.chainOk')}
        </Row>
        {names.length > 0 ? (
          <>
            <Row label={t('report.expires')}>
              {formatDay(report.not_after, i18n.language)}{' '}
              {report.expired
                ? t('expired')
                : t('daysLeft', { count: report.days_left })}
            </Row>
            <Row label={t('report.names')}>{names.join(', ')}</Row>
          </>
        ) : null}
        <Row label={t('report.newlyCovered')}>
          {covered.length > 0 ? covered.join(', ') : t('report.none')}
        </Row>
        {shadowed.length > 0 ? (
          <Row label={t('report.shadowed')} tone="warning">
            {shadowed.join(', ')}
          </Row>
        ) : null}
      </dl>
    </div>
  )
}

// ref: 9ef84f729da7
