import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RocketGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { SkeletonList } from '@/components/kit'
import { useProjectListOptional } from '../../queries/projects'
import {
  HUB_BLOCKERS,
  HUB_QUEUE_STATES,
  HUB_QUEUE_TYPES,
  useCancelHubWork,
  useHubQueue,
  type HubQueueItem,
} from '../../queries/hubQueue'
import type { HubSearch } from '../../lib/hubSearch'
import { HubError } from './HubError'
import { HubQueueRow } from './HubQueueRow'
import { HubSelect } from './HubSelect'

export function HubQueueView({
  search,
  apps,
  onSearchChange,
}: Readonly<{
  search: HubSearch
  apps: readonly string[]
  onSearchChange: (next: HubSearch) => void
}>) {
  const { t } = useTranslation('hub')
  const { app, type, state, blocker, project } = search
  const query = useHubQueue({ app, type, state, blocker, project })
  const projects = useProjectListOptional().data ?? []
  const cancel = useCancelHubWork()
  const [target, setTarget] = useState<HubQueueItem | null>(null)
  const filtered = Boolean(app || type || state || blocker || project)

  const select = (
    key: 'app' | 'type' | 'state' | 'blocker' | 'project',
    label: string,
    allLabel: string,
    options: readonly { value: string; label: string }[],
  ) => (
    <HubSelect
      label={label}
      allLabel={allLabel}
      value={search[key] ?? ''}
      options={options}
      onChange={(v) => {
        onSearchChange({ ...search, [key]: v || undefined })
      }}
    />
  )

  let body
  if (query.isPending) {
    body = <SkeletonList rows={5} />
  } else if (query.isError) {
    body = (
      <HubError
        message={query.error.message}
        onRetry={() => {
          void query.refetch()
        }}
      />
    )
  } else if (query.data.items.length === 0) {
    body = (
      <EmptyState
        icon={<RocketGlassIcon size="1.4em" />}
        title={filtered ? t('queue.noMatch') : t('queue.empty')}
        description={
          filtered ? t('empty.noMatchHint') : t('queue.emptyDescription')
        }
      />
    )
  } else {
    const data = query.data
    body = (
      <section aria-label={t('queue.title')} className="flex flex-col gap-2">
        <p className="text-xs text-muted-foreground">
          {t('queue.summary', {
            running: data.running,
            waiting: data.waiting,
            used: data.slots.used,
            total: data.slots.total,
          })}
          {data.queue_state === 'running' ? '' : ` ${t('queue.held')}`}
          {data.truncated ? ` ${t('queue.truncated')}` : ''}
        </p>
        <ul className="rounded-lg border border-border bg-card">
          {data.items.map((item) => (
            <HubQueueRow
              key={`${item.kind}:${item.id}`}
              item={item}
              onCancel={(next) => {
                cancel.reset()
                setTarget(next)
              }}
            />
          ))}
        </ul>
      </section>
    )
  }

  return (
    <>
      <form
        role="search"
        aria-label={t('filters.label')}
        className="flex flex-wrap items-center gap-3"
        onSubmit={(e) => {
          e.preventDefault()
        }}
      >
        {select(
          'app',
          t('filters.app'),
          t('filters.allApps'),
          apps.map((a) => ({ value: a, label: a })),
        )}
        {projects.length > 0 || project
          ? select(
              'project',
              t('queue.filters.project'),
              t('queue.filters.all'),
              projects.map((p) => ({ value: p.id, label: p.name })),
            )
          : null}
        {select(
          'type',
          t('filters.kind'),
          t('filters.allKinds'),
          HUB_QUEUE_TYPES.map((v) => ({
            value: v,
            label: t(`queue.type.${v}`),
          })),
        )}
        {select(
          'state',
          t('filters.status'),
          t('filters.allStatuses'),
          HUB_QUEUE_STATES.map((v) => ({
            value: v,
            label: t(`queue.state.${v}`),
          })),
        )}
        {select(
          'blocker',
          t('queue.filters.blocker'),
          t('queue.filters.all'),
          HUB_BLOCKERS.map((v) => ({
            value: v,
            label: t(`queue.blocker.${v}`),
          })),
        )}
        {filtered ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              onSearchChange({})
            }}
          >
            {t('filters.clear')}
          </Button>
        ) : null}
      </form>
      {body}
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) setTarget(null)
        }}
        tone="destructive"
        title={t('queue.confirm.title', { app: target?.app ?? '' })}
        description={t(
          target?.run_id ? 'queue.confirm.pipeline' : 'queue.confirm.deploy',
        )}
        confirmLabel={t('queue.confirm.confirm')}
        cancelLabel={t('queue.confirm.keep')}
        pending={cancel.isPending}
        error={cancel.error?.message ?? null}
        onConfirm={() => {
          if (!target?.cancel_path) return
          cancel.mutate(target.cancel_path, {
            onSuccess: () => {
              setTarget(null)
            },
          })
        }}
      />
    </>
  )
}

// ref: a21794b34946
