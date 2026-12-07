import { lazy, Suspense, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { checkMailDns, type MailCheckReport } from '@/queries/mailDns'
import { isMailUp, type MailStatus } from '@/queries/mailStatus'
import { useMailBackups } from '../../queries/mailBackup'
import {
  useMailboxes,
  useMailDomains,
  useMailQueue,
} from '../../queries/mailMailboxes'
import { MailChecklist } from './MailChecklist'
import { MailNextStep } from './MailNextStep'
import { nextStepOf } from './mailSetup'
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
  onReport: (r: MailCheckReport) => void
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
  onReport,
  onPreview,
  onTab,
}: Props) {
  const { t } = useTranslation('mailServer')
  const up = isMailUp(status)
  const [details, setDetails] = useState(false)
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
  const done = up && nextStepOf(status, report, facts) === null
  const checkDomain = domain || status.domain || domains?.[0]?.domain || ''
  const check = useMutation({
    mutationFn: () => checkMailDns({ domain: checkDomain }),
    onSuccess: onReport,
    onError: (e) =>
      toast.add({
        title: e instanceof Error ? e.message : t('ov.checkFailed'),
        type: 'error',
      }),
  })
  const items = report?.items ?? []
  const pass = items.filter((i) => i.status === 'pass').length
  const last = backups?.backups?.[0]
  return (
    <div className="space-y-3">
      {up ? (
        <ul aria-label={t('ov.statsLabel')} className="flex flex-wrap gap-2">
          <li>
            <button
              type="button"
              className={chipClass}
              onClick={() => onTab('domains')}
            >
              {report
                ? t('ov.chips.dns', { pass, total: items.length })
                : t('ov.chips.dnsNone')}
            </button>
          </li>
          {!report && checkDomain ? (
            <li>
              <Button
                size="xs"
                variant="outline"
                disabled={check.isPending}
                onClick={() => check.mutate()}
              >
                {check.isPending ? t('dns.checking') : t('ov.checkDns')}
              </Button>
            </li>
          ) : null}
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
              onClick={() => setDetails((v) => !v)}
            >
              {details ? t('ov.hideDetails') : t('ov.details')}
            </Button>
          </div>
          {details ? (
            <>
              <MailChecklist report={report} status={status} />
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
            report={report}
            domain={domain}
            onPreview={onPreview}
          />
          <MailChecklist report={report} status={status} />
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
