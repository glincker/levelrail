import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CirclePlusGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  reorderedRoutes,
  useAlertRoutes,
  useDeleteAlertRoute,
  useReorderAlertRoutes,
} from '../../queries/alertRoutes'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'
import { useProjectListOptional } from '../../queries/projects'
import type { AlertRoute } from '../../types/alertRoutes'
import { AlertRouteForm } from './AlertRouteForm'
import { AlertRoutePreviewCard } from './AlertRoutePreviewCard'

const RULES = ['firstMatch', 'additive', 'ownDisabled', 'noRetry'] as const

function DeleteRoute({ route }: { route: AlertRoute }) {
  const { t } = useTranslation('alertRouting')
  const remove = useDeleteAlertRoute()
  return (
    <ConfirmAction
      trigger={(open) => (
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-label={t('list.deleteNamed', { name: route.name })}
          onClick={open}
        >
          {t('list.delete')}
        </Button>
      )}
      title={t('list.deleteNamed', { name: route.name })}
      consequences={[t('list.deleteConsequence')]}
      confirmLabel={t('list.delete')}
      pending={remove.isPending}
      error={remove.error?.message}
      onConfirm={(close) => {
        remove.mutate(route.id, { onSuccess: close })
      }}
    />
  )
}

export function AlertRoutingPanel() {
  const { t } = useTranslation('alertRouting')
  const routes = useAlertRoutes()
  const channelQuery = useNotificationChannelsOptional()
  const projects = useProjectListOptional()
  const reorder = useReorderAlertRoutes()
  const [editing, setEditing] = useState<string | null>(null)
  const channels = channelQuery.data ?? []
  const all = routes.data ?? []
  // Default routes are evaluated last, so they are listed last.
  const ordered = [
    ...all.filter((r) => !r.default),
    ...all.filter((r) => r.default),
  ]
  const movable = all.filter((r) => !r.default)
  const nextPosition = Math.max(0, ...all.map((r) => r.position)) + 10

  function summary(r: AlertRoute): string {
    if (r.default) return t('list.defaultMatch')
    const project = projects.data?.find((p) => p.id === r.project_id)
    const parts = [
      r.app && `${t('match.app')}: ${r.app}`,
      r.project_id && `${t('match.project')}: ${project?.name ?? r.project_id}`,
      r.team_id && !r.app && `${t('match.team')}: ${r.team_id}`,
      r.severity && `${t('match.severity')}: ${r.severity}`,
      r.kind && `${t('match.kind')}: ${r.kind}`,
    ].filter(Boolean)
    return parts.length > 0 ? parts.join(' / ') : t('list.matchesAll')
  }

  function channelName(id: string): string {
    const c = channels.find((x) => x.id === id)
    if (!c) return id
    return c.enabled ? c.name : t('disabledName', { name: c.name })
  }

  function move(r: AlertRoute, delta: -1 | 1) {
    reorder.mutate(reorderedRoutes(all, r.id, delta))
  }

  return (
    <section className="space-y-3" aria-label={t('title')}>
      <ul className="list-disc space-y-0.5 pl-5 text-sm text-muted-foreground">
        {RULES.map((k) => (
          <li key={k}>{t(`rules.${k}`)}</li>
        ))}
      </ul>
      <div className="flex justify-end">
        {channelQuery.data && channels.length === 0 ? (
          <Button
            size="sm"
            variant="outline"
            render={<Link to="/settings/notification-channels" />}
          >
            {t('list.addChannel')}
          </Button>
        ) : (
          <Button
            type="button"
            size="sm"
            disabled={channels.length === 0 || editing === 'new'}
            onClick={() => {
              setEditing('new')
            }}
          >
            <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
            {t('list.new')}
          </Button>
        )}
      </div>
      {editing === 'new' && (
        <AlertRouteForm
          nextPosition={nextPosition}
          channels={channels}
          onDone={() => {
            setEditing(null)
          }}
        />
      )}
      {routes.isLoading ? (
        <TableSkeleton columnCount={3} rowCount={3} />
      ) : routes.error ? (
        <p role="alert" className="text-sm text-destructive">
          {routes.error.message}
        </p>
      ) : ordered.length === 0 ? (
        <p className="text-sm">{t('list.empty')}</p>
      ) : (
        <ol className="divide-y rounded-lg border bg-card">
          {ordered.map((r) => {
            const index = movable.findIndex((x) => x.id === r.id)
            return (
              <li key={r.id} className="space-y-2 p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <div className="min-w-0 flex-1">
                    <p className="flex flex-wrap items-center gap-2 text-sm font-medium break-words">
                      {r.name}
                      {r.default && (
                        <Badge variant="info">{t('list.default')}</Badge>
                      )}
                      {r.continue && <Badge variant="outline">continue</Badge>}
                      {!r.enabled && (
                        <Badge variant="muted">{t('list.off')}</Badge>
                      )}
                    </p>
                    <p className="text-xs break-words text-muted-foreground">
                      {summary(r)}{' '}
                      {t('list.to', { channel: channelName(r.channel_id) })}
                    </p>
                  </div>
                  {!r.default && (
                    <>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={index === 0 || reorder.isPending}
                        aria-label={t('list.moveUp', { name: r.name })}
                        onClick={() => {
                          move(r, -1)
                        }}
                      >
                        <span aria-hidden="true">↑</span>
                      </Button>
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        disabled={
                          index === movable.length - 1 || reorder.isPending
                        }
                        aria-label={t('list.moveDown', { name: r.name })}
                        onClick={() => {
                          move(r, 1)
                        }}
                      >
                        <span aria-hidden="true">↓</span>
                      </Button>
                    </>
                  )}
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    aria-label={t('list.editNamed', { name: r.name })}
                    aria-expanded={editing === r.id}
                    onClick={() => {
                      setEditing(editing === r.id ? null : r.id)
                    }}
                  >
                    {t('list.edit')}
                  </Button>
                  <DeleteRoute route={r} />
                </div>
                {editing === r.id && (
                  <AlertRouteForm
                    route={r}
                    nextPosition={nextPosition}
                    channels={channels}
                    onDone={() => {
                      setEditing(null)
                    }}
                  />
                )}
              </li>
            )
          })}
        </ol>
      )}
      {reorder.error && (
        <p role="alert" className="text-sm text-destructive">
          {reorder.error.message}
        </p>
      )}
      <AlertRoutePreviewCard channels={channels} />
    </section>
  )
}

// ref: 050140c8d376
