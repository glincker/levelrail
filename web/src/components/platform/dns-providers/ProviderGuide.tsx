import { Summary } from '@/components/ui/summary'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { dnsProviderHelpQueryOptions } from '@/queries/dnsProviderHelp'

/** Beta chip for a provider the server marks as not yet verified live. */
export function ProviderBetaBadge({ id }: Readonly<{ id: string }>) {
  const { t } = useTranslation('dnsProviders')
  const help = useQuery(dnsProviderHelpQueryOptions()).data?.find(
    (p) => p.id === id,
  )
  if (help?.status !== 'beta') return null
  return <Badge variant="warning">{t('guide.beta')}</Badge>
}

/** "How to get this key": steps, scopes, allowlist note and links from the server. */
export function ProviderGuide({ id }: Readonly<{ id: string }>) {
  const { t } = useTranslation('dnsProviders')
  const help = useQuery(dnsProviderHelpQueryOptions()).data?.find(
    (p) => p.id === id,
  )
  if (!help || help.steps.length === 0) return null
  return (
    <details className="group rounded-lg bg-muted/40 p-3 text-sm">
      <Summary className="font-medium focus-visible:outline-2 focus-visible:outline-ring">
        {t('guide.title')}
      </Summary>
      <div className="mt-2 grid gap-2">
        {help.status === 'beta' && help.status_note ? (
          <p className="text-xs text-muted-foreground">{help.status_note}</p>
        ) : null}
        <ol className="grid list-decimal gap-1 pl-5 text-xs">
          {help.steps.map((s) => (
            <li key={s}>{s}</li>
          ))}
        </ol>
        {help.scopes.length > 0 ? (
          <ul aria-label={t('guide.scopes')} className="flex flex-wrap gap-1.5">
            {help.scopes.map((s) => (
              <li key={s}>
                <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">
                  {s}
                </code>
              </li>
            ))}
          </ul>
        ) : null}
        {help.ip_allowlist ? (
          <Badge variant="warning" className="w-fit">
            {t('guide.ipAllowlist')}
          </Badge>
        ) : null}
        {help.eligibility ? (
          <p className="text-xs text-muted-foreground">{help.eligibility}</p>
        ) : null}
        <div className="flex flex-wrap gap-2">
          {help.key_page_url ? (
            <a
              href={help.key_page_url}
              target="_blank"
              rel="noreferrer noopener"
              className={buttonVariants({ size: 'sm' })}
            >
              {t('guide.keyPage')}
            </a>
          ) : null}
          {help.doc_url ? (
            <a
              href={help.doc_url}
              target="_blank"
              rel="noreferrer noopener"
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              {t('guide.docs')}
            </a>
          ) : null}
        </div>
      </div>
    </details>
  )
}

// ref: 818c4eb5ca3e
