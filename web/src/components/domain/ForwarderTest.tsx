import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useTestForwarder } from '../../queries/domainPolicies'
import type { Forwarder } from '../../queries/domainPolicyTypes'
import { FieldMessage } from './PolicyShared'

export function ForwarderTest({
  app,
  domain,
  rule,
}: {
  app: string
  domain: string
  rule: Forwarder
}) {
  const { t } = useTranslation('domainPolicies')
  const test = useTestForwarder(app, domain)
  // An answer belongs to the rule that was sent, not to later edits of it.
  const current =
    JSON.stringify(test.variables) === JSON.stringify(rule) ? test : null
  const res = current?.data

  return (
    <div className="space-y-1">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={!rule.url || test.isPending}
        onClick={() => test.mutate(rule)}
      >
        {test.isPending ? t('forwarders.testing') : t('forwarders.test')}
      </Button>
      <FieldMessage message={current?.error?.message} />
      {res ? (
        <div role="status" className="text-xs">
          <p className={cn(res.ok ? 'text-foreground' : 'text-destructive')}>
            {res.message}
          </p>
          {res.url ? (
            <p className="break-all font-mono text-muted-foreground">
              GET {res.url} (Host {res.host})
            </p>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

// ref: 40516010d4f3
