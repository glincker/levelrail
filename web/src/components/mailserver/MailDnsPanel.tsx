import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { DomainDnsSetup } from '@/components/dns/DomainDnsSetup'
import { Card } from '@/components/ui/card'
import { formatDateTime } from '@/lib/formatDate'
import {
  mailDnsAppliedKey,
  useMailDnsApplied,
  type MailCheckReport,
} from '@/queries/mailDns'
import type { MailStatus } from '@/queries/mailStatus'

/** MailDnsPanel hosts the shared DNS wizard for the mail domain. */
export function MailDnsPanel({
  onReport,
  onDomain,
  defaults,
  demo = false,
  previewToken = 0,
}: {
  report?: MailCheckReport | undefined
  onReport: (r: MailCheckReport) => void
  onDomain?: (domain: string) => void
  defaults?: Pick<MailStatus, 'domain' | 'hostname'>
  demo?: boolean
  previewToken?: number
}) {
  const queryClient = useQueryClient()
  const [picked, setPicked] = useState('')
  const domain = picked || defaults?.domain || ''
  return (
    <div className="space-y-4">
      <DomainDnsSetup
        kind="mail"
        defaults={defaults}
        demo={demo}
        onReport={(r) => {
          void queryClient.invalidateQueries({ queryKey: mailDnsAppliedKey })
          onReport(r)
        }}
        onDomain={(d) => {
          setPicked(d)
          onDomain?.(d)
        }}
        previewToken={previewToken}
      />
      {demo || !domain ? null : <AppliedRecords domain={domain} />}
    </div>
  )
}

function AppliedRecords({ domain }: { domain: string }) {
  const { t } = useTranslation('mailServer')
  const { data, error, isPending } = useMailDnsApplied(domain)
  const entries = data?.entries ?? []
  return (
    <Card className="space-y-2 p-4 text-sm">
      <h3 className="font-semibold">{t('applied.title', { domain })}</h3>
      {isPending ? (
        <p className="text-muted-foreground">{t('applied.loading')}</p>
      ) : null}
      {error ? (
        <p role="alert" className="break-words text-destructive">
          {t('applied.failed', { message: error.message })}
        </p>
      ) : null}
      {data && entries.length === 0 ? (
        <p className="text-muted-foreground">{t('applied.none')}</p>
      ) : null}
      <ul className="space-y-2">
        {entries.map((e) => (
          <li key={e.applied_at} className="space-y-0.5">
            <p className="text-xs text-muted-foreground">
              {t('applied.by', {
                when: formatDateTime(e.applied_at),
                actor: e.actor,
                provider: e.provider,
              })}
            </p>
            <ul>
              {(e.records ?? []).map((r) => (
                <li key={`${r.type}/${r.name}`} className="font-mono break-all">
                  {r.type} {r.name}
                </li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
    </Card>
  )
}
