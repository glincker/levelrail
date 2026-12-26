import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { BoxesGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { LoadError } from '@/components/LoadError'
import { appListQueryOptions } from '../queries/apps'
import { useDatabases } from '../queries/databases'
import { useAppStartAfter, useSetAppStartAfter } from '../queries/appStartAfter'

interface Choice {
  ref: string
  name: string
  engine?: string
}

// What this app waits for before it starts, after a reboot or restart.
export function AppStartAfterCard({ appName }: { appName: string }) {
  const { t } = useTranslation('appStartAfter')
  const { t: to } = useTranslation('appOverview')
  const current = useAppStartAfter(appName)
  const save = useSetAppStartAfter(appName)
  const apps = useQuery(appListQueryOptions())
  const databases = useDatabases()
  const entries = current.data?.start_after ?? []
  const selected = entries.map((e) => e.ref)

  const choices: Choice[] = [
    ...(databases.data ?? []).map((d) => ({
      ref: `database:${d.name}`,
      name: d.name,
      engine: d.engine,
    })),
    ...(apps.data ?? [])
      .filter((a) => a.name !== appName)
      .map((a) => ({ ref: `app:${a.name}`, name: a.name })),
  ]
  // Entries outside the current environment scope stay visible and removable.
  for (const e of entries) {
    if (!choices.some((c) => c.ref === e.ref)) {
      choices.push({ ref: e.ref, name: e.name, engine: e.engine })
    }
  }

  const toggle = (ref: string, on: boolean) =>
    save.mutate(on ? [...selected, ref] : selected.filter((r) => r !== ref), {
      onSuccess: () => toast.add({ title: t('saved'), type: 'success' }),
      onError: (err: Error) =>
        toast.add({
          title: t('failed'),
          description: err.message,
          type: 'error',
        }),
    })

  const failed = [current, apps, databases].find((q) => q.isError && !q.data)

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>
          {t('description', {
            seconds: current.data?.timeout_seconds ?? 300,
          })}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        {failed ? (
          <LoadError
            error={failed.error}
            onRetry={() => void failed.refetch()}
          />
        ) : choices.length === 0 ? (
          <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
            <span>{t('empty')}</span>
            <Link
              to="/apps/new"
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {to('deploys.createApp')}
            </Link>
            <Link
              to="/databases"
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {to('deploys.createDatabase')}
            </Link>
          </div>
        ) : null}
        {choices.map((c) => {
          const state = entries.find((e) => e.ref === c.ref)?.state
          return (
            <label key={c.ref} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={selected.includes(c.ref)}
                disabled={!current.data || save.isPending}
                onCheckedChange={(on) => toggle(c.ref, on === true)}
              />
              {c.engine && isBrandIconName(c.engine) ? (
                <BrandIcon name={c.engine} className="size-4" />
              ) : (
                <BoxesGlassIcon className="size-4" aria-hidden />
              )}
              <span>{c.name}</span>
              {state && state !== 'ok' ? (
                <span className="text-muted-foreground">
                  {t(`state.${state}`)}
                </span>
              ) : null}
            </label>
          )
        })}
      </CardContent>
    </Card>
  )
}

export default AppStartAfterCard

// ref: 6d6835909bda
