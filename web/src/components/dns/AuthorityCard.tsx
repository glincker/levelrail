import { useTranslation } from 'react-i18next'
import { Card } from '@/components/ui/card'
import { useDnsAuthority } from '../../queries/dnsAuthority'

/** Who answers DNS for a domain, and what that means for failover. */
export function AuthorityCard({ domain }: { domain: string }) {
  const { t } = useTranslation('domainDetail')
  const { data, error, isPending } = useDnsAuthority(domain)
  const servers = data?.name_servers ?? []
  const risks = data?.risks ?? []
  return (
    <Card className="space-y-2 p-4 text-sm">
      <h2 className="font-semibold">{t('authority.title')}</h2>
      {isPending ? (
        <p className="text-muted-foreground">{t('authority.loading')}</p>
      ) : null}
      {error ? (
        <p role="alert" className="break-words text-destructive">
          {t('authority.failed', { message: error.message })}
        </p>
      ) : null}
      {data ? (
        <>
          <ul className="space-y-0.5">
            {servers.map((s) => (
              <li key={s.name} className="break-all">
                <span className="font-mono">{s.name}</span>{' '}
                <span className="text-muted-foreground">({s.provider})</span>
              </li>
            ))}
          </ul>
          {risks.length > 0 ? (
            <ul className="list-disc space-y-0.5 pl-5">
              {risks.map((r) => (
                <li key={r}>{r}</li>
              ))}
            </ul>
          ) : (
            <p className="text-muted-foreground">{t('authority.noRisks')}</p>
          )}
          {data.ttl === undefined ? (
            <p className="text-muted-foreground">{t('authority.ttlUnknown')}</p>
          ) : null}
        </>
      ) : null}
    </Card>
  )
}

// ref: c722b33914b8
