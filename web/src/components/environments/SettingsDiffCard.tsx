import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT, type UntypedT } from '@/i18n/untypedNamespaceT'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import {
  useCopyHealth,
  useSettingsDiff,
  type HealthCopyPlan,
  type SettingsDiffApp,
  type SettingsDiffItem,
} from '../../queries/environmentSettingsDiff'

const PAGES = {
  health: '/apps/$name/health',
  health_config: '/apps/$name/health',
  memory: '/apps/$name/resources',
  cpu: '/apps/$name/resources',
  volumes: '/apps/$name/volumes',
  env_keys: '/apps/$name/environment',
  domains: '/apps/$name/domains',
} as const

function shown(t: UntypedT, field: string, value: string): string {
  if (!value) return t('none')
  if (field === 'memory') return `${Math.round(Number(value) / 1048576)} MiB`
  if (field === 'cpu') return `${Number(value) / 1e9} CPU`
  return value
}

function ItemLine({
  item,
  app,
  names,
}: {
  item: SettingsDiffItem
  app: SettingsDiffApp
  names: [string, string]
}) {
  const t = useUntypedNamespaceT('environmentSettingsDiff')
  const page = PAGES[item.field as keyof typeof PAGES] ?? '/apps/$name'
  return (
    <li className="flex flex-wrap items-center gap-2 text-sm">
      <Badge variant={item.group === 'look' ? 'warning' : 'outline'}>
        {t(`group.${item.group}`)}
      </Badge>
      <span className="font-medium">{t(`field.${item.field}`)}</span>
      <span className="min-w-0 break-words text-muted-foreground">
        {names[0]}: {shown(t, item.field, item.a)}, {names[1]}:{' '}
        {shown(t, item.field, item.b)}
      </span>
      <span className="ml-auto flex gap-2">
        {[app.app_a, app.app_b].map((name) =>
          name ? (
            <Link
              key={name}
              to={page}
              params={{ name }}
              className="text-xs underline underline-offset-2"
            >
              {t('open', { name })}
            </Link>
          ) : null,
        )}
      </span>
    </li>
  )
}

function CopyDialog({
  plan,
  onClose,
}: {
  plan: HealthCopyPlan
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('environmentSettingsDiff')
  const copy = useCopyHealth()
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('dialog.title', { name: plan.target_app })}
      subtitle={t('dialog.subtitle', {
        source: plan.source_app,
        target: plan.target_app,
      })}
    >
      <div className="space-y-3 text-sm">
        {(['before', 'after'] as const).map((side) => (
          <div key={side}>
            <p className="font-medium">{t(`dialog.${side}`)}</p>
            <pre className="overflow-x-auto rounded-md bg-muted/40 p-2 text-xs">
              {plan[side] ? JSON.stringify(plan[side], null, 2) : t('none')}
            </pre>
          </div>
        ))}
        {plan.port_differs ? (
          <p className="text-warning">{t('dialog.portDiffers')}</p>
        ) : null}
        <p className="text-muted-foreground">{t('dialog.effect')}</p>
        {copy.error ? (
          <p role="alert" className="text-destructive">
            {copy.error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button variant="outline" onClick={onClose}>
          {t('dialog.cancel')}
        </Button>
        <Button
          disabled={copy.isPending || copy.isError}
          onClick={() => copy.mutate(plan, { onSuccess: onClose })}
        >
          {t('dialog.confirm', { name: plan.target_app })}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

export function SettingsDiffCard({
  projectId,
  a,
  b,
}: {
  projectId: string
  a: string
  b: string
}) {
  const t = useUntypedNamespaceT('environmentSettingsDiff')
  const diff = useSettingsDiff(projectId, a, b)
  const [plan, setPlan] = useState<HealthCopyPlan | null>(null)
  if (diff.isPending) return <Skeleton className="h-24 w-full" />
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LayersGlassIcon className="size-5 text-muted-foreground" />
          {t('title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {diff.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {diff.error.message}
          </p>
        ) : diff.data.apps.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : (
          diff.data.apps.map((app) => {
            const names: [string, string] = [diff.data.a.name, diff.data.b.name]
            const health = app.health_copy
            return (
              <section
                key={`${app.app_a ?? ''}:${app.app_b ?? ''}`}
                className="space-y-2 rounded-lg border p-2.5"
              >
                <p className="text-sm font-medium">{app.key}</p>
                {app.status !== 'paired' ? (
                  <p className="text-sm text-muted-foreground">
                    {t(`status.${app.status}`, {
                      app: app.app_a ?? app.app_b,
                      env: app.status === 'missing_in_a' ? names[0] : names[1],
                    })}
                  </p>
                ) : app.items.length === 0 ? (
                  <p className="text-sm text-muted-foreground">{t('same')}</p>
                ) : (
                  <ul className="space-y-1.5">
                    {app.items.map((item) => (
                      <ItemLine
                        key={item.field}
                        item={item}
                        app={app}
                        names={names}
                      />
                    ))}
                  </ul>
                )}
                {health?.allowed ? (
                  <Button size="sm" onClick={() => setPlan(health)}>
                    {t('copy', { name: health.target_app })}
                  </Button>
                ) : health ? (
                  <p className="text-xs text-muted-foreground">
                    {t(`refused.${health.reason_code ?? ''}`, {
                      name: health.target_app,
                    })}{' '}
                    <Link
                      to="/apps/$name/health"
                      params={{ name: health.target_app }}
                      className="underline underline-offset-2"
                    >
                      {t('open', { name: health.target_app })}
                    </Link>
                  </p>
                ) : null}
              </section>
            )
          })
        )}
      </CardContent>
      {plan ? <CopyDialog plan={plan} onClose={() => setPlan(null)} /> : null}
    </Card>
  )
}

// ref: d42abe807733
