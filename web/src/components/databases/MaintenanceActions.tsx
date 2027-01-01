import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { apiRequest } from '../../lib/apiRequest'
import { useApiMutation } from '../../queries/useApiMutation'

type Run = {
  id: string
  schema: string
  table: string
  action: string
  state: 'running' | 'succeeded' | 'failed' | 'cancelled'
  error?: string
  percent?: number
}

const ACTIONS = ['vacuum_analyze', 'analyze', 'reindex', 'vacuum_full'] as const
type Action = (typeof ACTIONS)[number]

const POLL_MS = 2000

const base = (db: string) =>
  `/api/v1/databases/${encodeURIComponent(db)}/maintenance`

/** MaintenanceActions runs the fixed maintenance statements on the finding's table. */
export function MaintenanceActions({
  database,
  object,
}: {
  database: string
  object: string
}) {
  const { t } = useTranslation('dbAdvisor')
  const dot = object.indexOf('.')
  const schema = object.slice(0, dot)
  const table = object.slice(dot + 1)
  const [confirming, setConfirming] = useState(false)
  const runs = useQuery({
    queryKey: ['database-maintenance', database] as const,
    queryFn: ({ signal }) =>
      apiRequest<{ runs?: Run[] }>(base(database), {
        method: 'GET',
        fallbackMessage: 'list maintenance failed',
        signal,
      }),
    refetchInterval: (q) =>
      q.state.data?.runs?.some((r) => r.state === 'running') ? POLL_MS : false,
  })
  const onError = (err: Error) => {
    toast.add({
      title: t('maintenance.failed'),
      description: err.message,
      type: 'error',
    })
  }
  const start = useApiMutation({
    fn: (action: Action) =>
      apiRequest<Run>(base(database), {
        method: 'POST',
        body: { schema, table, action, confirm: table },
        fallbackMessage: 'start maintenance failed',
      }),
    invalidate: [['database-maintenance', database]],
    onError,
  })
  const cancel = useApiMutation({
    fn: (id: string) =>
      apiRequest<Run>(`${base(database)}/${encodeURIComponent(id)}/cancel`, {
        method: 'POST',
        fallbackMessage: 'cancel maintenance failed',
      }),
    invalidate: [['database-maintenance', database]],
    onError,
  })
  if (dot < 0) return null
  const last = runs.data?.runs?.find(
    (r) => r.schema === schema && r.table === table,
  )
  const running = last?.state === 'running'

  return (
    <div className="space-y-1">
      <div className="flex flex-wrap items-center gap-2">
        {ACTIONS.map((action) => (
          <Button
            key={action}
            type="button"
            size="xs"
            variant="outline"
            disabled={running || start.isPending}
            onClick={() => {
              if (action === 'vacuum_full') setConfirming(true)
              else start.mutate(action)
            }}
          >
            {t(`maintenance.action.${action}`)}
          </Button>
        ))}
      </div>
      {last ? (
        <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span>
            {t(`maintenance.state.${last.state}`)}
            {last.percent === undefined ? '' : ` ${String(last.percent)}%`}
            {last.error ? `: ${last.error}` : ''}
          </span>
          {running ? (
            <Button
              type="button"
              size="xs"
              variant="ghost"
              disabled={cancel.isPending}
              onClick={() => {
                cancel.mutate(last.id)
              }}
            >
              {t('maintenance.cancel')}
            </Button>
          ) : null}
        </p>
      ) : null}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('maintenance.fullTitle', { table: object })}
        description={t('maintenance.fullWarning')}
        confirmLabel={t('maintenance.action.vacuum_full')}
        requireTyped={table}
        onConfirm={() => {
          setConfirming(false)
          start.mutate('vacuum_full')
        }}
      />
    </div>
  )
}

// ref: 1d5f14b90a8e
