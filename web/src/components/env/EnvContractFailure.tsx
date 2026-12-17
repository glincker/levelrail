import { Summary } from '@/components/ui/summary'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { parseBlockedViolations } from '../../lib/envContract'
import type { EnvContractViolation } from '../../queries/envContract'
import { useBrand } from '../../hooks/useBrand'
import { ContractList } from './ContractList'
import { EnvContractViolationRow } from './EnvContractCard'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { clientName } from '../../lib/cliCommand'

export const ENV_CONTRACT_BLOCKED_CODE = 'env_contract_blocked'

/** EnvContractFailure explains a deploy the env contract blocked: key names and reasons, never values. */
export function EnvContractFailure({
  appName,
  code,
  message,
}: {
  appName: string
  code: string | undefined | null
  message: string | undefined | null
}) {
  if (code !== ENV_CONTRACT_BLOCKED_CODE) return null
  const violations = parseBlockedViolations(message) ?? []
  return <BlockedPanel appName={appName} violations={violations} />
}

function BlockedPanel({
  appName,
  violations,
}: {
  appName: string
  violations: EnvContractViolation[]
}) {
  const { t } = useTranslation('envContract')
  const brand = useBrand()
  return (
    <section
      aria-label={t('failure.title')}
      className="mt-2 space-y-2 rounded-md border border-border bg-background/60 p-2"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium">{t('failure.title')}</p>
        <Link
          to="/apps/$name/environment"
          params={{ name: appName }}
          hash="env-contract"
          className={cn(buttonVariants({ size: 'sm' }))}
        >
          {t('failure.fix')}
        </Link>
      </div>
      {violations.length > 0 ? (
        <ContractList
          items={violations}
          label={t('failure.title')}
          itemKey={(v) => `${v.kind}:${v.key}`}
          renderItem={(v) => (
            <EnvContractViolationRow violation={v} action={null} />
          )}
        />
      ) : null}
      <details className="text-xs text-muted-foreground">
        <Summary>{t('cli.summary')}</Summary>
        <code className="mt-1 block font-mono">
          {`${clientName(brand)} apps env contract check ${appName}`}
        </code>
      </details>
    </section>
  )
}
