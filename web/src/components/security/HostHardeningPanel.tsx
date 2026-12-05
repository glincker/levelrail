import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { CodeBlock } from '@/components/ui/code-block'
import { SettingsCardSkeleton } from '@/components/settings/SettingsSkeletons'
import type security from '../../locales/en/security.json'
import {
  hostHardeningQueryOptions,
  type PostureStatus,
} from '../../queries/securityCenter'

type Host = (typeof security)['host']

const BADGE: Record<PostureStatus, 'success' | 'destructive' | 'warning'> = {
  pass: 'success',
  fail: 'destructive',
  unknown: 'warning',
}

// Server text newer than this build falls back to the raw code.
function has<K extends 'reasons' | 'steps'>(
  table: K,
  key: string,
  en: Host,
): key is keyof Host[K] & string {
  return Object.hasOwn(en[table], key)
}

export function HostHardeningPanel() {
  const { t, i18n } = useTranslation('security')
  const { data, error, isPending } = useQuery(hostHardeningQueryOptions())
  if (isPending) return <SettingsCardSkeleton rows={3} rowVariant="line" />
  if (error) {
    return <p className="text-sm text-destructive">{t('host.loadError')}</p>
  }
  if (!data.available || !data.report || !data.plan) {
    return (
      <p className="text-sm text-muted-foreground">{t('host.unavailable')}</p>
    )
  }
  const en = i18n.getResourceBundle('en', 'security') as { host: Host }
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-base">{t('host.title')}</CardTitle>
          <p className="text-sm text-muted-foreground">
            {t('host.description')}
          </p>
        </CardHeader>
        <CardContent>
          <ul className="divide-y text-sm">
            {data.report.checks.map((c) => (
              <li
                key={c.id}
                className="flex flex-wrap items-baseline gap-x-3 gap-y-1 py-2"
              >
                <Badge variant={BADGE[c.status]}>
                  {t(`host.status.${c.status}`)}
                </Badge>
                <span className="font-medium">{t(`host.checks.${c.id}`)}</span>
                {c.reason ? (
                  <span className="text-muted-foreground">
                    {has('reasons', c.reason, en.host)
                      ? t(`host.reasons.${c.reason}`)
                      : c.reason}
                  </span>
                ) : null}
                {c.source ? (
                  <code className="break-all text-xs text-muted-foreground">
                    {c.source}
                  </code>
                ) : null}
              </li>
            ))}
          </ul>
        </CardContent>
      </Card>
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="text-base">{t('host.planTitle')}</CardTitle>
          {data.plan.lockout_risk ? (
            <p role="alert" className="text-sm font-medium text-destructive">
              {t('host.lockout')}
            </p>
          ) : null}
        </CardHeader>
        <CardContent className="space-y-3 text-sm">
          {data.plan.steps.length === 0 ? (
            <p className="text-muted-foreground">{t('host.planEmpty')}</p>
          ) : null}
          <ol className="list-decimal space-y-3 pl-5">
            {data.plan.steps.map((s) => {
              const title = has('steps', s.id, en.host)
                ? t(`host.steps.${s.id}`)
                : s.title
              return (
                <li key={s.id} className="min-w-0 space-y-1">
                  <p>{title}</p>
                  <CodeBlock
                    code={s.commands.join('\n')}
                    language="bash"
                    label={title}
                  />
                </li>
              )
            })}
          </ol>
        </CardContent>
      </Card>
    </div>
  )
}

// ref: 8004378ee25f
