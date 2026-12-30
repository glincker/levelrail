import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { copyText } from '@/lib/clipboard'
import { useDomainSecurityHeaders } from '../../queries/domainSecurityHeaders'
import { Section } from './PolicyShared'
import { headerRuleFromCommand } from './securityHeaderRule'
import type { HeaderRule } from '../../queries/domainPolicyTypes'

export function SecurityHeadersReport({
  app,
  domain,
  rules,
  max,
  onSet,
}: {
  app: string
  domain: string
  rules: HeaderRule[]
  max: number
  onSet: (rule: HeaderRule) => void
}) {
  const { t } = useTranslation('domainPolicies')
  const { data, error, isFetching, refetch } = useDomainSecurityHeaders(
    app,
    domain,
  )
  return (
    <Section
      title={t('securityReport.title')}
      description={t('securityReport.help')}
    >
      {error ? (
        <p role="alert" className="text-xs text-destructive">
          {t('securityReport.loadError', { message: error.message })}
        </p>
      ) : !data ? (
        <Skeleton className="h-24 w-full" />
      ) : !data.checked ? (
        <p role="status" className="text-xs text-muted-foreground">
          {data.reason === 'blocked_address'
            ? t('securityReport.blocked')
            : t('securityReport.failed', { url: data.url })}
        </p>
      ) : (
        <ul className="space-y-2">
          {data.headers.map((h) => {
            const rule = h.present
              ? null
              : headerRuleFromCommand(h.name, h.command)
            const inForm = rules.some(
              (r) =>
                r.side === 'response' &&
                r.op !== 'remove' &&
                r.name.toLowerCase() === h.name.toLowerCase(),
            )
            return (
              <li key={h.name} className="space-y-1">
                <div className="flex flex-wrap items-center gap-2">
                  <Badge variant={h.present ? 'success' : 'warning'}>
                    {h.present
                      ? t('securityReport.present')
                      : t('securityReport.missing')}
                  </Badge>
                  <span className="font-mono text-xs break-all">{h.name}</span>
                  {rule && !inForm ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={rules.length >= max}
                      aria-label={t('securityReport.setLabel', {
                        name: h.name,
                      })}
                      onClick={() => onSet(rule)}
                    >
                      {t('securityReport.set')}
                    </Button>
                  ) : null}
                  {!h.present && inForm ? (
                    <span
                      role="status"
                      className="text-xs text-muted-foreground"
                    >
                      {t('securityReport.inForm')}
                    </span>
                  ) : null}
                </div>
                {!h.present && h.command ? (
                  <div className="flex items-center gap-2">
                    <code className="min-w-0 flex-1 rounded bg-muted px-2 py-1 font-mono text-xs break-all">
                      {h.command}
                    </code>
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="outline"
                      aria-label={t('securityReport.copy', { name: h.name })}
                      onClick={() => {
                        void copyText(h.command ?? '', undefined, {
                          title: t('securityReport.copied'),
                        })
                      }}
                    >
                      <CopyGlassIcon className="size-5" aria-hidden="true" />
                    </Button>
                  </div>
                ) : null}
              </li>
            )
          })}
        </ul>
      )}
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={isFetching}
        onClick={() => void refetch()}
      >
        {t('securityReport.recheck')}
      </Button>
    </Section>
  )
}

// ref: 4acccf7f5ca2
