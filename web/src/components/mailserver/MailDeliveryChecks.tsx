import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { formatDateTime } from '@/lib/formatDate'
import type {
  DeliveryCheck,
  DeliveryCheckStatus,
} from '../../queries/mailDelivery'
import type { MailDnsSpec } from '../../queries/mailDns'
import { Reason } from './mailPanelUi'

const tone: Record<
  DeliveryCheckStatus,
  'success' | 'warning' | 'destructive' | 'muted'
> = {
  pass: 'success',
  warn: 'warning',
  fail: 'destructive',
  unknown: 'muted',
  skipped: 'muted',
}

/** Results of the last delivery check, with the exact value to set where there is one. */
export function MailDeliveryChecks({
  check,
  canFix,
  onFix,
}: {
  check: DeliveryCheck | null
  canFix: boolean
  onFix: (spec: MailDnsSpec) => void
}) {
  const { t } = useTranslation('mailDelivery')
  if (!check) {
    return <p className="text-xs text-muted-foreground">{t('neverChecked')}</p>
  }
  return (
    <div className="space-y-2 text-xs">
      <p className="text-muted-foreground">
        {t('checkedAt', { time: formatDateTime(new Date(check.checked_at)) })}
        {check.partial && ` ${t('partial')}`}
      </p>
      {check.fixes.map((spec) => (
        <Reason key={spec.domain} why={canFix ? undefined : t('needsRoot')}>
          <Button size="sm" disabled={!canFix} onClick={() => onFix(spec)}>
            {t('fixDns', { domain: spec.domain })}
          </Button>
        </Reason>
      ))}
      <ul className="divide-y divide-border">
        {check.checks.map((c) => (
          <li key={`${c.id}|${c.target}`} className="space-y-1 py-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant={tone[c.status]}>{t(`status.${c.status}`)}</Badge>
              <span className="font-medium">{t(`check.${c.id}`)}</span>
              <span className="break-all text-muted-foreground">
                {c.target}
              </span>
            </div>
            <p className="break-words">{c.message}</p>
            {c.set && c.status !== 'pass' && (
              <div className="flex flex-wrap items-center gap-2">
                <span>{t('setReverse', { address: c.target })}</span>
                <code className="break-all">{c.set}</code>
                <CopyButton
                  size="sm"
                  variant="outline"
                  value={c.set}
                  title={t('copy')}
                >
                  {t('copy')}
                </CopyButton>
              </div>
            )}
            {c.where && c.status !== 'pass' && (
              <p className="text-muted-foreground">{c.where}</p>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: f3a94421b8c8
