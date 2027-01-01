import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useMailDnsChecks, type MailCheckReport } from '@/queries/mailDns'
import { isMailUp, type MailStatus } from '@/queries/mailStatus'
import { useMailBackups } from '../../queries/mailBackup'
import {
  useMailboxes,
  useMailDomains,
  useMailQueue,
} from '../../queries/mailMailboxes'
import { MailChecklist } from './MailChecklist'
import { MailNextStep } from './MailNextStep'
import { MAX_CHECKED_DOMAINS, mailDomainNames, nextStepOf } from './mailSetup'
import { MailPortsCard } from './MailPortsCard'
import type { MailTab } from './mailTabs'
import { formatDate } from '@/lib/formatDate'

const MailCertCard = lazy(() =>
  import('./MailCertCard').then((m) => ({ default: m.MailCertCard })),
)

interface Props {
  status: MailStatus
  report: MailCheckReport | undefined
  domain: string
  details: boolean
  onDetails: (open: boolean) => void
  onPreview: () => void
  onTab: (tab: MailTab) => void
}

const chipClass =
  'inline-flex items-center gap-1 rounded-full border border-border bg-card px-2.5 py-1 text-xs hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring'

/** Calm landing: stat chips plus one next step, collapsing to a single line once set up. */
export function MailOverview({
  status,
  report,
  domain,
  details,
  onDetails,
  onPreview,
  onTab,
}: Props) {
  const { t } = useTranslation('mailServer')
  const up = isMailUp(status)
  const backups = useMailBackups(up ? (status.app ?? '') : '').data
  const queue = useMailQueue(up).data
  const domains = useMailDomains(up).data
  const boxes = useMailboxes(up).data
  const facts =
    domains && boxes && backups
      ? {
          domains: domains.length,
          mailboxes: boxes.length,
          backups: backups.backups?.length ?? 0,
        }
      : undefined
  // Same live checks as the daily panel, so both agree on DNS problems.
  const checks = useMailDnsChecks(
    up
      ? mailDomainNames(status, domains ?? []).slice(0, MAX_CHECKED_DOMAINS)
      : [],
  )
  const failing = checks.find((q) =>
    q.data?.items.some((i) => i.status === 'fail' || i.status === 'warn'),
  )?.data
  const shownReport = failing ?? report
  const done =
    up &&
    !checks.some((q) => q.isPending) &&
    nextStepOf(status, shownReport, facts) === null
  const last = backups?.backups?.[0]
  return (
    <div className="space-y-3">
      {up ? (
        <ul aria-label={t('ov.statsLabel')} className="flex flex-wrap gap-2">
          <li>
            <button
              type="button"
              className={chipClass}
              onClick={() => onTab('backups')}
            >
              {last
                ? t('ov.chips.backup', {
                    when: formatDate(new Date(last.created_at)),
                  })
                : t('ov.chips.backupNone')}
            </button>
          </li>
          {queue && queue.queued > 0 ? (
            <li>
              <span className={chipClass}>
                {t('ov.chips.queue', { count: queue.queued })}
              </span>
            </li>
          ) : null}
        </ul>
      ) : null}
      {done ? (
        <div className="space-y-3">
          <div className="flex items-center gap-2 text-sm">
            <CircleCheckGlassIcon className="text-tone-success" size="1.3em" />
            <span className="font-medium">{t('ov.allSet')}</span>
            <Button
              size="xs"
              variant="ghost"
              aria-expanded={details}
              onClick={() => onDetails(!details)}
            >
              {details ? t('ov.hideDetails') : t('ov.details')}
            </Button>
          </div>
          {details ? (
            <>
              <MailChecklist report={shownReport} status={status} />
              <MailPortsCard />
              {up ? (
                <Suspense fallback={null}>
                  <MailCertCard installed />
                </Suspense>
              ) : null}
            </>
          ) : null}
        </div>
      ) : (
        <>
          <MailNextStep
            status={status}
            report={shownReport}
            domain={domain}
            onPreview={onPreview}
          />
          <MailChecklist report={shownReport} status={status} />
          <MailPortsCard />
          {up ? (
            <Suspense fallback={null}>
              <MailCertCard installed />
            </Suspense>
          ) : null}
        </>
      )}
    </div>
  )
}
