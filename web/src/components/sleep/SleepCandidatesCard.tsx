import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MoonGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'
import { appSleepKeys, appSleepQueryOptions } from '../../queries/appSleep'
import {
  matchSleepFix,
  sleepCandidatesKey,
  useSleepCandidates,
  type MatchedFix,
  type SleepCandidate,
} from '../../queries/sleepCandidates'

const LIST_LIMIT = 8

// internal/appsleep's warning codes.
const WARNING_CODES = new Set([
  'no_domain',
  'direct_traffic_only',
  'background_work_invisible',
  'trial_deployment',
  'multiple_replicas',
  'dependency_of_other_apps',
  'stateful_image',
  'last_wake_failed',
])

function Warnings({ codes }: Readonly<{ codes: string[] }>) {
  const { t } = useTranslation('sleepBulk')
  const known = codes.filter((c) => WARNING_CODES.has(c))
  if (known.length === 0) return null
  return (
    <ul className="list-disc pl-4 text-xs text-tone-warning">
      {known.map((c) => (
        <li key={c}>{t(`candidates.warnings.${c}`)}</li>
      ))}
    </ul>
  )
}

type Request = Extract<MatchedFix, { kind: 'request' }>

function SettingsLink({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('sleepBulk')
  return (
    <Link
      to="/apps/$name/sleep"
      params={{ name }}
      className={buttonVariants({ size: 'sm', variant: 'ghost' })}
    >
      {t('candidates.open')}
    </Link>
  )
}

function BlockedRow({
  name,
  canAct,
}: Readonly<{ name: string; canAct: boolean }>) {
  const { t } = useTranslation('sleepBulk')
  const client = useQueryClient()
  const { data, error, isPending, refetch } = useQuery(
    appSleepQueryOptions(name),
  )
  const [pending, setPending] = useState<{ label: string; req: Request }>()
  const apply = useApiMutation({
    fn: (req: Request) =>
      apiRequest<unknown>(req.path, {
        method: req.method,
        body: req.body,
        fallbackMessage: 'sleep fix failed',
      }),
    invalidate: [sleepCandidatesKey],
  })

  return (
    <li className="space-y-1 py-2">
      <div className="flex items-center justify-between gap-3">
        <span className="min-w-0 text-sm font-medium break-all">{name}</span>
        <SettingsLink name={name} />
      </div>
      {isPending ? (
        <p className="text-xs text-muted-foreground">
          {t('candidates.loading')}
        </p>
      ) : null}
      {error ? (
        <LoadError
          title={t('candidates.error', { message: error.message })}
          error={error}
          onRetry={() => void refetch()}
        />
      ) : null}
      {(data?.blockers ?? []).map((b) => {
        const fix = b.fix
        const matched = fix ? matchSleepFix(name, fix) : null
        return (
          <div
            key={b.code}
            className="flex flex-wrap items-start justify-between gap-2"
          >
            <p className="min-w-0 flex-1 basis-56 text-xs text-muted-foreground">
              <span className="font-medium text-foreground">{b.title}. </span>
              {b.detail}
              {fix && !matched ? ` ${t('candidates.unknownFix')}` : null}
            </p>
            {fix && canAct && matched?.kind === 'request' ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={apply.isPending}
                onClick={() => setPending({ label: fix.label, req: matched })}
              >
                {fix.label}
              </Button>
            ) : null}
            {fix && matched?.kind === 'domains' ? (
              <Link
                to="/apps/$name/domains"
                params={{ name }}
                className={buttonVariants({ size: 'sm', variant: 'outline' })}
              >
                {fix.label}
              </Link>
            ) : null}
          </div>
        )
      })}
      {pending ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setPending(undefined)
          }}
          title={t('candidates.confirmTitle', { label: pending.label, name })}
          description={t('candidates.confirmBody')}
          confirmLabel={t('candidates.apply')}
          pending={apply.isPending}
          onConfirm={() => {
            apply.mutate(pending.req, {
              onSuccess: () => {
                setPending(undefined)
                toast.add({ title: t('candidates.applied', { name }) })
                void client.invalidateQueries({
                  queryKey: appSleepKeys.detail(name),
                })
              },
              onError: (err) => {
                setPending(undefined)
                toast.add({ title: err.message, type: 'error' })
              },
            })
          }}
        >
          <pre className="overflow-x-auto rounded-md bg-muted p-2 text-xs">
            {`${pending.req.method} ${pending.req.path}\n${JSON.stringify(pending.req.body)}`}
          </pre>
        </ConfirmDialog>
      ) : null}
    </li>
  )
}

function Rows({
  title,
  apps,
  render,
}: Readonly<{
  title: string
  apps: SleepCandidate[]
  render: (app: SleepCandidate) => React.ReactNode
}>) {
  const { t } = useTranslation('sleepBulk')
  if (apps.length === 0) return null
  return (
    <div>
      <h4 className="text-xs font-medium text-muted-foreground">{title}</h4>
      <ul className="divide-y divide-border">
        {apps.slice(0, LIST_LIMIT).map(render)}
      </ul>
      {apps.length > LIST_LIMIT ? (
        <p className="text-xs text-muted-foreground">
          {t('candidates.more', { count: apps.length - LIST_LIMIT })}
        </p>
      ) : null}
    </div>
  )
}

/** SleepCandidatesCard lists apps that could sleep and, for those that cannot, why. */
export default function SleepCandidatesCard() {
  const { t } = useTranslation('sleepBulk')
  const canAct = useCanDeploy()
  const { data, error, refetch } = useSleepCandidates()

  if (error) {
    return (
      <LoadError
        title={t('candidates.error', { message: error.message })}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  const apps = data?.apps ?? []
  const could = apps.filter((a) => a.eligible && !a.enabled)
  const blocked = apps.filter((a) => !a.eligible)
  if (could.length === 0 && blocked.length === 0) return null

  return (
    <Card>
      <CardContent className="space-y-3 p-5">
        <div>
          <h3 className="flex items-center gap-2 text-sm font-semibold">
            <MoonGlassIcon className="size-5" aria-hidden="true" />
            {t('candidates.title')}
          </h3>
          <p className="text-xs text-muted-foreground">
            {t('candidates.intro')}
          </p>
        </div>
        <Rows
          title={t('candidates.blocked')}
          apps={blocked}
          render={(a) => (
            <BlockedRow key={a.name} name={a.name} canAct={canAct} />
          )}
        />
        <Rows
          title={t('candidates.could')}
          apps={could}
          render={(a) => (
            <li key={a.name} className="space-y-1 py-1.5">
              <div className="flex items-center justify-between gap-3">
                <span className="min-w-0 text-sm break-all">{a.name}</span>
                <SettingsLink name={a.name} />
              </div>
              <Warnings codes={a.warning_codes ?? []} />
            </li>
          )}
        />
      </CardContent>
    </Card>
  )
}

// ref: 0c0677baa89e
