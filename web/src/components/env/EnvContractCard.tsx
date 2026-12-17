import { Summary } from '@/components/ui/summary'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  CircleCheckGlassIcon,
  PencilGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import type { AppDetail } from '../../types/appDetail'
import { envSignature } from '../../lib/envContract'
import {
  useEnvContract,
  useEnvContractCheck,
  useSaveEnvContract,
  type EnvContractMode,
  type EnvContractRule,
  type EnvContractViolation,
} from '../../queries/envContract'
import { useBrand } from '../../hooks/useBrand'
import { ContractList } from './ContractList'
import { EnvContractRulesEditor } from './EnvContractRulesEditor'
import type { EnvFocusRequest } from './EnvironmentEditor'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import { clientName } from '../../lib/cliCommand'

export type EnvFixRequest = Omit<EnvFocusRequest, 'nonce'>

const MODE_STYLE: Record<EnvContractMode, 'outline' | 'warning' | 'default'> = {
  off: 'outline',
  warn: 'warning',
  block: 'default',
}

export function EnvContractViolationRow({
  violation,
  action,
}: {
  violation: EnvContractViolation
  action: React.ReactNode
}) {
  const { t } = useTranslation('envContract')
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 px-1 py-2">
      <div className="min-w-0 space-y-0.5">
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <TriangleAlertGlassIcon
            className="size-5 text-destructive"
            aria-hidden
          />
          <span className="font-mono font-medium break-all">
            {violation.key}
          </span>
          <Badge variant="outline">{t(`kinds.${violation.kind}`)}</Badge>
        </p>
        <p className="text-xs text-muted-foreground">{violation.reason}</p>
      </div>
      {action}
    </div>
  )
}

/** EnvContractCard shows the app's env contract, its live violations and a fix for each. */
export function EnvContractCard({
  app,
  onFix,
}: {
  app: AppDetail
  onFix: (req: EnvFixRequest) => void
}) {
  const { t } = useTranslation('envContract')
  const brand = useBrand()
  const contract = useEnvContract(app.name)
  const signature = envSignature([
    app.env,
    app.env_meta,
    app.secret_env,
    app.database_env,
    app.vault_env,
  ])
  const check = useEnvContractCheck(app.name, signature)
  const save = useSaveEnvContract(app.name)
  const [editing, setEditing] = useState(false)
  const root = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (window.location.hash === '#env-contract') {
      root.current?.scrollIntoView({ block: 'start' })
    }
  }, [])

  const rules: EnvContractRule[] = contract.data?.rules ?? []
  const violations: EnvContractViolation[] = check.data?.violations ?? []
  const mode = check.data?.mode ?? contract.data?.mode

  const fixLabel = (v: EnvContractViolation) => t(`fix.${v.kind}`)
  const runFix = (v: EnvContractViolation) => {
    onFix({
      key: v.key,
      action: v.kind === 'not_secret_but_sensitive' ? 'convert' : 'focus',
      reason: v.kind === 'malformed' ? v.reason : undefined,
    })
  }

  const saveRules = (next: EnvContractRule[]) => {
    save.mutate(next, {
      onSuccess: () => {
        setEditing(false)
        toast.add({ title: t('edit.saved'), type: 'success' })
      },
      onError: (error) => {
        toast.add({ title: error.message, type: 'error' })
      },
    })
  }

  return (
    <Card id="env-contract" ref={root}>
      <CardHeader>
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="space-y-1">
            <CardTitle>{t('title')}</CardTitle>
            <CardDescription>{t('description')}</CardDescription>
          </div>
          <div className="flex items-center gap-2">
            {mode ? (
              <Link
                to="/settings/security-runtime"
                search={{ q: 'env.contract.mode' }}
                aria-label={t('mode.link', { mode: t(`mode.${mode}`) })}
                className="rounded-full focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              >
                <Badge variant={MODE_STYLE[mode]}>
                  {t(`mode.${mode}`)}
                  <span className="ml-1 font-mono text-xs opacity-70">
                    {mode}
                  </span>
                </Badge>
              </Link>
            ) : null}
            {!editing ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={contract.isPending}
                onClick={() => {
                  setEditing(true)
                }}
              >
                <PencilGlassIcon size="1.4em" aria-hidden />
                {t('edit.open')}
              </Button>
            ) : null}
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {contract.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {t('loadFailed')}
          </p>
        ) : null}

        {editing ? (
          <EnvContractRulesEditor
            rules={rules}
            saving={save.isPending}
            onSave={saveRules}
            onCancel={() => {
              setEditing(false)
            }}
          />
        ) : (
          <>
            <section aria-label={t('violations.title')} className="space-y-1">
              <h3 className="text-sm font-medium">{t('violations.title')}</h3>
              {check.isError ? (
                <p role="alert" className="text-sm text-destructive">
                  {t('violations.loadFailed')}
                </p>
              ) : violations.length === 0 ? (
                <p className="flex items-center gap-2 text-sm text-muted-foreground">
                  <CircleCheckGlassIcon
                    className="size-5 text-tone-success"
                    aria-hidden
                  />
                  {check.isPending
                    ? t('violations.loading')
                    : rules.length === 0
                      ? t('violations.noRules')
                      : t('violations.clean')}
                </p>
              ) : (
                <ContractList
                  items={violations}
                  label={t('violations.title')}
                  itemKey={(v) => `${v.kind}:${v.key}`}
                  renderItem={(v) => (
                    <EnvContractViolationRow
                      violation={v}
                      action={
                        <Button
                          type="button"
                          size="sm"
                          onClick={() => {
                            runFix(v)
                          }}
                        >
                          {fixLabel(v)}
                        </Button>
                      }
                    />
                  )}
                />
              )}
            </section>

            <section aria-label={t('rules.title')} className="space-y-1">
              <h3 className="text-sm font-medium">{t('rules.title')}</h3>
              {rules.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {contract.isPending ? t('rules.loading') : t('rules.empty')}
                </p>
              ) : (
                <ContractList
                  items={rules}
                  label={t('rules.title')}
                  itemKey={(r) => r.key}
                  renderItem={(r) => (
                    <div className="flex flex-wrap items-center gap-2 px-1 py-2 text-sm">
                      <span className="font-mono font-medium break-all">
                        {r.key}
                      </span>
                      <Badge variant={r.required ? 'accent' : 'outline'}>
                        {r.required ? t('rules.required') : t('rules.optional')}
                      </Badge>
                      {r.format ? (
                        <Badge variant="outline" className="font-mono">
                          {r.format}
                        </Badge>
                      ) : null}
                      {r.secret ? (
                        <Badge variant="outline">{t('rules.secret')}</Badge>
                      ) : null}
                      <Badge variant="outline">
                        {t(
                          r.source === 'template' || r.source === 'import'
                            ? `source.${r.source}`
                            : 'source.manual',
                        )}
                      </Badge>
                    </div>
                  )}
                />
              )}
            </section>
          </>
        )}

        <details className="text-xs text-muted-foreground">
          <Summary>{t('cli.summary')}</Summary>
          <code className="mt-1 block font-mono">
            {`${clientName(brand)} apps env contract check ${app.name}`}
          </code>
        </details>
      </CardContent>
    </Card>
  )
}
