import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import type { DeployAttempt } from '../types/deployAttempt'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { buttonVariants } from './ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { formatAttemptDuration } from '../lib/observabilityFormat'
import { formatDateTime } from '@/lib/formatDate'

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex justify-between gap-4 py-1.5 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-all text-right font-mono text-xs text-foreground">
        {children}
      </dd>
    </div>
  )
}

// Opens from a deploy marker on any metric chart: what the deploy was, its
// commit and how it ended, with a link to its logs.
export function DeployMarkerDetails({
  appName,
  attempt,
  onClose,
}: {
  appName: string
  attempt: DeployAttempt | null
  onClose: () => void
}) {
  const { t } = useTranslation('observability')
  const duration = attempt ? formatAttemptDuration(attempt) : null
  return (
    <ModalShell
      open={attempt !== null}
      onOpenChange={(open) => {
        if (!open) {
          onClose()
        }
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        {attempt ? (
          <>
            <ModalHeader>
              <DialogTitle>
                {t('deployDetails.title', {
                  status: t(`deployStatus.${attempt.status}`),
                })}
              </DialogTitle>
              <DialogDescription>
                {formatDateTime(new Date(attempt.started_at))}
              </DialogDescription>
            </ModalHeader>
            <dl className="divide-y divide-border">
              <Row label={t('deployDetails.image')}>
                {attempt.image}
                {attempt.image ? (
                  <CopyButton
                    value={attempt.image}
                    variant="ghost"
                    className="ml-1"
                    aria-label={t('deployDetails.copyImage')}
                  />
                ) : null}
              </Row>
              {attempt.commit_sha ? (
                <Row label={t('deployDetails.commit')}>
                  {attempt.commit_sha.slice(0, 7)}
                  <CopyButton
                    value={attempt.commit_sha}
                    variant="ghost"
                    className="ml-1"
                    aria-label={t('deployDetails.copyCommit')}
                  />
                </Row>
              ) : null}
              {attempt.source ? (
                <Row label={t('deployDetails.source')}>{attempt.source}</Row>
              ) : null}
              {duration ? (
                <Row label={t('deployDetails.duration')}>{duration}</Row>
              ) : null}
              {attempt.error ? (
                <Row label={t('deployDetails.error')}>{attempt.error}</Row>
              ) : null}
            </dl>
            <Link
              to="/apps/$name/deploys/$deployId/logs"
              params={{ name: appName, deployId: attempt.id }}
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {t('deployDetails.openLogs')}
            </Link>
          </>
        ) : null}
      </div>
    </ModalShell>
  )
}
