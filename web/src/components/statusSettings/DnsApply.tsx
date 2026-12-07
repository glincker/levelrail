import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import {
  useStatusDomainDns,
  type StatusDnsRecord,
  type StatusDnsResult,
} from '../../queries/statusPageDomain'
import { Gate } from './Gate'

const line = (r: StatusDnsRecord) => `${r.type} ${r.name} -> ${r.value}`

// Always previews before writing, and asks again before replacing a record.
export function DnsApply({
  provider,
  isRoot,
}: {
  provider: string
  isRoot: boolean
}) {
  const { t } = useTranslation('statusPage')
  const dns = useStatusDomainDns()
  const [replace, setReplace] = useState(false)
  const [result, setResult] = useState<StatusDnsResult | null>(null)

  function run(confirm: boolean, withReplace: boolean) {
    setReplace(withReplace)
    dns.mutate(
      { confirm, replace: withReplace },
      { onSuccess: (res) => setResult(res) },
    )
  }

  const preview = result?.dns === 'preview' ? result : null
  const writes =
    preview?.planned === 'created' || preview?.planned === 'updated'
  const failed = result?.dns === 'error' || result?.dns === 'skipped'

  return (
    <div className="space-y-2">
      <Gate reason={isRoot ? null : t('perm.root')}>
        {({ disabled, describedBy }) => (
          <Button
            type="button"
            size="sm"
            aria-describedby={describedBy}
            disabled={disabled || dns.isPending}
            onClick={() => {
              run(false, false)
            }}
          >
            {t('domain.dnsPreview', { provider })}
          </Button>
        )}
      </Gate>
      {dns.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {dns.error.message}
        </p>
      ) : null}
      {result ? (
        <div
          role={failed ? 'alert' : 'status'}
          className="space-y-2 rounded-lg border border-border bg-muted/40 p-3 text-sm"
        >
          <p className="font-medium">
            {preview ? t('domain.dnsPreviewTitle') : t('domain.dnsResultTitle')}
          </p>
          <p className="text-muted-foreground">{result.message}</p>
          {result.record ? (
            <p className="font-mono text-xs break-all">{line(result.record)}</p>
          ) : null}
          {result.replaced?.map((r) => (
            <p key={line(r)} className="font-mono text-xs break-all">
              {t('domain.dnsRemoves', { record: line(r) })}
            </p>
          ))}
          <div className="flex flex-wrap gap-2">
            {preview?.planned === 'conflict' ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={dns.isPending}
                onClick={() => {
                  run(false, true)
                }}
              >
                {t('domain.dnsShowReplace')}
              </Button>
            ) : null}
            {writes && !replace ? (
              <Button
                type="button"
                size="sm"
                disabled={dns.isPending}
                onClick={() => {
                  run(true, false)
                }}
              >
                {t('domain.dnsConfirm')}
              </Button>
            ) : null}
            {writes && replace ? (
              <ConfirmAction
                trigger={(open) => (
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    disabled={dns.isPending}
                    onClick={open}
                  >
                    {t('domain.dnsReplace')}
                  </Button>
                )}
                title={t('domain.dnsReplaceTitle')}
                consequences={[
                  t('domain.dnsReplaceWarn'),
                  ...(result.replaced ?? []).map(line),
                ]}
                confirmLabel={t('domain.dnsReplace')}
                onConfirm={(close) => {
                  close()
                  run(true, true)
                }}
              />
            ) : null}
          </div>
        </div>
      ) : null}
    </div>
  )
}

// ref: 0a1964ad11d7
