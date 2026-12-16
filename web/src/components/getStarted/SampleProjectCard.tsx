import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { APP_POLL_INTERVAL_MS } from '../../lib/firstApp'
import {
  SAMPLE_PROJECT,
  createSampleProject,
  readSampleProject,
  removeSampleProject,
} from '../../lib/sampleProject'
import { useAppListOptional } from '../../queries/apps'

const SAMPLE_KEY = ['sample-project'] as const

type Health = 'live' | 'failed' | 'deploying'

const BADGE = {
  live: 'default',
  failed: 'destructive',
  deploying: 'muted',
} as const

/** One-click app plus linked database in its own project, removable in one action. */
export function SampleProjectCard({
  embedded = false,
}: {
  // Embedded under the sample app row: no own border and a secondary create button.
  embedded?: boolean
}) {
  const t = useUntypedNamespaceT('getStarted')
  const client = useQueryClient()
  const [confirm, setConfirm] = useState(false)
  const { data } = useQuery({
    queryKey: SAMPLE_KEY,
    queryFn: readSampleProject,
    retry: false,
    refetchInterval: (query) => {
      const s = query.state.data
      return s?.database?.provisionState === 'pending'
        ? APP_POLL_INTERVAL_MS
        : false
    },
  })
  const { data: apps } = useAppListOptional()
  const refresh = () => client.invalidateQueries()
  const create = useMutation({
    meta: { errorToast: false },
    mutationFn: createSampleProject,
    onSettled: refresh,
  })
  const remove = useMutation({
    meta: { errorToast: false },
    mutationFn: removeSampleProject,
    onSuccess: () => {
      setConfirm(false)
      create.reset()
    },
    onSettled: refresh,
  })

  if (!data) return null
  const exists = data.app || Boolean(data.database)
  const complete = data.app && Boolean(data.database) && data.linked
  const entry = Array.isArray(apps)
    ? apps.find((a) => a.name === SAMPLE_PROJECT.app)
    : undefined
  const appHealth: Health =
    entry?.status.variant === 'success'
      ? 'live'
      : entry?.status.variant === 'destructive'
        ? 'failed'
        : 'deploying'
  const dbHealth: Health =
    data.database?.provisionState === 'failed'
      ? 'failed'
      : data.database?.provisionState === 'pending'
        ? 'deploying'
        : 'live'

  return (
    <section
      aria-labelledby="sample-project"
      className={
        embedded
          ? 'space-y-2 px-4 py-3'
          : 'space-y-2 rounded-lg border border-border bg-card px-4 py-3'
      }
    >
      <div className="flex flex-wrap items-center gap-3">
        <div className="min-w-0 flex-1">
          <h2 id="sample-project" className="text-sm font-semibold">
            {t('project.title')}
          </h2>
          <p className="text-xs text-muted-foreground">
            {t('project.description')}
          </p>
        </div>
        {complete || data.taken.length > 0 ? null : (
          <Button
            size="sm"
            variant={embedded ? 'outline' : 'default'}
            disabled={create.isPending || remove.isPending}
            onClick={() => {
              create.mutate()
            }}
          >
            {create.isPending
              ? t('project.creating')
              : exists
                ? t('project.finish')
                : t('project.create')}
          </Button>
        )}
        {exists || data.projectId ? (
          <Button
            size="sm"
            variant="outline"
            disabled={create.isPending || remove.isPending}
            onClick={() => {
              remove.reset()
              setConfirm(true)
            }}
          >
            {t('project.remove')}
          </Button>
        ) : null}
      </div>
      {exists ? (
        <ul className="flex flex-wrap gap-x-6 gap-y-1 text-sm" role="status">
          {data.app ? (
            <li className="flex items-center gap-2">
              <Link
                to="/apps/$name"
                params={{ name: SAMPLE_PROJECT.app }}
                className="underline underline-offset-4"
              >
                {SAMPLE_PROJECT.app}
              </Link>
              <Badge variant={BADGE[appHealth]}>
                {t(`project.state.${appHealth}`)}
              </Badge>
            </li>
          ) : null}
          {data.database ? (
            <li className="flex items-center gap-2">
              <Link
                to="/databases/$name"
                params={{ name: SAMPLE_PROJECT.database }}
                className="underline underline-offset-4"
              >
                {SAMPLE_PROJECT.database}
              </Link>
              <Badge variant={BADGE[dbHealth]}>
                {dbHealth === 'live'
                  ? t('project.state.created')
                  : t(`project.state.${dbHealth}`)}
              </Badge>
              {data.database.reason ? (
                <span className="text-xs text-muted-foreground">
                  {data.database.reason}
                </span>
              ) : null}
            </li>
          ) : null}
          {data.linked ? (
            <li className="text-muted-foreground">
              {t('project.linked', { env: SAMPLE_PROJECT.envVar })}
            </li>
          ) : null}
        </ul>
      ) : null}
      {data.taken.length > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('project.taken', { names: data.taken.join(', ') })}
        </p>
      ) : null}
      {create.isError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('project.createError', { message: create.error.message })}
          </AlertDescription>
        </Alert>
      ) : null}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        tone="destructive"
        title={t('project.confirmTitle')}
        description={t('project.confirmBody', {
          app: SAMPLE_PROJECT.app,
          database: SAMPLE_PROJECT.database,
        })}
        confirmLabel={t('project.remove')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          remove.mutate()
        }}
      />
    </section>
  )
}

// ref: 94621da31e0e
