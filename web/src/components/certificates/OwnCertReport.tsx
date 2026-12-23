import { useTranslation } from 'react-i18next'
import {
  CertificateGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  ShieldCheckGlassIcon,
  ShieldAlertGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import type { OwnCertValidation } from '../../queries/tlsLibrary'
import { HEALTH_TONE, TONE_TEXT, type ExpiryTone } from './certHealth'
import { CertMessages } from './CertMessages'
import { ExpiryRing, NameChips } from './CertRowParts'
import { formatDay } from './trustedCaDates'
import { wildcardFirst } from './ownCertNames'
import { TruncatedText } from '@/components/ui/TruncatedText'

function Pill({ tone, children }: { tone: ExpiryTone; children: string }) {
  return (
    <span
      className={cn(
        'inline-flex h-5 items-center rounded-full border border-border px-2 text-[0.6875rem] font-medium',
        TONE_TEXT[tone],
      )}
    >
      {children}
    </span>
  )
}

/** The certificate chain drawn from the leaf down to its issuer. */
function ChainSteps({
  leaf,
  length,
  issuer,
  trusted,
  hasRoot,
}: {
  leaf: string
  length: number
  issuer?: string
  trusted: boolean
  hasRoot: boolean
}) {
  const { t } = useTranslation('ownCerts')
  const middle = Math.max(0, length - 1)
  const steps = [
    { id: 'leaf', label: leaf, hint: t('report.leaf') },
    ...Array.from({ length: middle }, (_, i) => {
      const kind = t(
        hasRoot && i === middle - 1 ? 'report.root' : 'report.intermediate',
      )
      return {
        id: `mid-${String(i)}`,
        // The issuer named in the report signed the leaf, so it is the first step up.
        label: i === 0 && issuer ? issuer : kind,
        hint: kind,
      }
    }),
  ]
  return (
    <ol aria-label={t('report.chain')} className="space-y-0">
      {steps.map((s, i) => (
        <li key={s.id} className="flex gap-2">
          <span className="flex flex-col items-center">
            <span
              className={cn(
                'inline-flex size-6 shrink-0 items-center justify-center rounded-full border',
                i === 0
                  ? 'border-state-accent bg-state-selected text-foreground'
                  : 'border-border bg-muted text-muted-foreground',
              )}
            >
              <CertificateGlassIcon size="0.85em" aria-hidden="true" />
            </span>
            {i < steps.length - 1 ? (
              <span aria-hidden="true" className="h-3 w-px bg-border" />
            ) : null}
          </span>
          <span className="flex min-w-0 flex-col pb-1 leading-tight">
            <TruncatedText
              as="span"
              text={s.label}
              className="truncate font-mono text-xs text-foreground"
            />
            <span className="text-[0.6875rem] text-muted-foreground">
              {s.hint}
            </span>
          </span>
        </li>
      ))}
      <li className="flex items-center gap-2 pl-1 text-[0.6875rem]">
        {trusted ? (
          <ShieldCheckGlassIcon
            size="1.1em"
            aria-hidden="true"
            className="text-tone-success"
          />
        ) : (
          <ShieldAlertGlassIcon
            size="1.1em"
            aria-hidden="true"
            className="text-tone-warning"
          />
        )}
        <span className={trusted ? 'text-tone-success' : 'text-tone-warning'}>
          {trusted ? t('report.trusted') : t('report.untrusted')}
        </span>
      </li>
    </ol>
  )
}

/** Visual result of a certificate check: chain, validity, names, badges and host impact. */
export function OwnCertReport({
  result,
  hideErrors = false,
  hasRoot = false,
}: {
  result: OwnCertValidation
  /** Set when errors are already shown beside the file that caused them. */
  hideErrors?: boolean
  /** Set when the pasted chain ends in a self signed certificate. */
  hasRoot?: boolean
}) {
  const { t, i18n } = useTranslation('ownCerts')
  const { report, impact } = result
  const errors = report.errors ?? []
  const warnings = report.warnings ?? []
  const names = wildcardFirst(report.sans ?? [])
  const covered = impact.newly_covered ?? []
  const shadowed = impact.shadowed_by_app_upload ?? []
  // An unreadable file reports the zero time: show only what is wrong with it.
  const parsed = Date.parse(report.not_after ?? '') > 0
  const tone = report.expired
    ? HEALTH_TONE.expired
    : result.valid
      ? HEALTH_TONE.healthy
      : 'warn'
  return (
    <div role="status" className="space-y-2.5">
      {hideErrors ? null : (
        <CertMessages
          tone="danger"
          title={t('report.problems')}
          messages={errors}
        />
      )}
      {parsed ? (
        <div className="grid gap-3 rounded-lg border border-border bg-card p-3 sm:grid-cols-[minmax(0,1fr)_auto]">
          <div className="min-w-0 space-y-2">
            <div className="flex flex-wrap gap-1.5">
              <span
                className={cn(
                  'inline-flex h-5 items-center gap-1 rounded-full border border-border px-2 text-[0.6875rem] font-medium',
                  report.key_matches ? 'text-tone-success' : 'text-tone-danger',
                )}
                title={t('report.key')}
              >
                {report.key_matches ? (
                  <CircleCheckGlassIcon size="1em" aria-hidden="true" />
                ) : (
                  <CircleXGlassIcon size="1em" aria-hidden="true" />
                )}
                {report.key_matches
                  ? t('report.keyMatches')
                  : t('report.keyMismatch')}
              </span>
              <span
                title={t('report.chain')}
                className="inline-flex h-5 items-center rounded-full border border-border px-2 text-[0.6875rem] font-medium text-muted-foreground"
              >
                {report.chain_reordered
                  ? t('report.chainRepaired')
                  : t('report.chainOk')}
              </span>
              {names.some((n) => n.startsWith('*.')) ? (
                <Pill tone="muted">{t('report.wildcard')}</Pill>
              ) : null}
            </div>
            {names.length > 0 ? (
              <div className="space-y-1">
                <p className="text-xs font-medium text-muted-foreground">
                  {t('report.names')}
                </p>
                <span aria-hidden="true">
                  <NameChips names={names} max={4} className="flex-wrap" />
                </span>
                <span className="sr-only">{names.join(', ')}</span>
              </div>
            ) : null}
            <ChainSteps
              leaf={names[0] ?? t('report.leaf')}
              length={report.chain_length}
              issuer={report.issuer}
              trusted={report.trusted}
              hasRoot={hasRoot}
            />
            {report.trust_problem ? (
              <p className="text-xs text-tone-warning">
                {report.trust_problem}
              </p>
            ) : null}
          </div>
          <div className="flex items-start sm:flex-col sm:items-end">
            <ExpiryRing
              notAfter={report.not_after}
              days={report.expired ? -1 : report.days_left}
              tone={tone}
              label={
                report.expired
                  ? t('expired')
                  : t('daysLeft', { count: report.days_left })
              }
              date={formatDay(report.not_after, i18n.language)}
            />
          </div>
        </div>
      ) : null}
      <CertMessages
        tone="warning"
        title={t('report.warnings')}
        messages={warnings}
      />
      {parsed ? (
        <div className="space-y-1.5 rounded-lg border border-border bg-card p-3">
          <p className="text-xs font-medium text-muted-foreground">
            {t('report.newlyCovered')}
          </p>
          {covered.length > 0 ? (
            <ul className="flex flex-wrap gap-1">
              {covered.map((h) => (
                <li
                  key={h}
                  className="rounded-full bg-tone-success-soft px-2 py-px font-mono text-[0.6875rem] text-tone-success"
                >
                  {h}
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-xs text-muted-foreground">{t('report.none')}</p>
          )}
          {shadowed.length > 0 ? (
            <>
              <p className="pt-1 text-xs font-medium text-tone-warning">
                {t('report.shadowed')}
              </p>
              <ul className="flex flex-wrap gap-1">
                {shadowed.map((h) => (
                  <li
                    key={h}
                    className="rounded-full bg-tone-warning-soft px-2 py-px font-mono text-[0.6875rem] text-tone-warning"
                  >
                    {h}
                  </li>
                ))}
              </ul>
            </>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

// ref: 9ef84f729da7
