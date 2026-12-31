import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  LockGlassIcon,
  RestoreGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { SkeletonLine } from '@/components/kit'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { cn } from '@/lib/utils'
import { LoadError } from '../LoadError'
import { formatDateTime } from '../../lib/formatDate'
import { ApiError } from '../../lib/apiError'
import { useRootAnswer } from '../../hooks/useIsRoot'
import { useUpdateSnapshot, useSnapshotPages } from '../../queries/timeMachine'
import type { RestoreRequest } from '../../types/timeMachine'
import { RestoreDialog } from './RestoreDialog'
import { SaveDialog } from './SaveDialog'
import { SnapshotDetail, type DetailTab } from './SnapshotDetail'
import { SnapshotTimeline } from './SnapshotTimeline'
import { matchesResource } from './sentence'

export function TimeMachineView({
  selectedId,
  tab,
  onSelect,
  onTab,
}: Readonly<{
  selectedId?: number
  tab: DetailTab
  onSelect: (id?: number) => void
  onTab: (tab: DetailTab) => void
}>) {
  const { t } = useTranslation('timeMachine')
  const { root, failed, retry } = useRootAnswer()
  const pages = useSnapshotPages(root === true)
  const pin = useUpdateSnapshot()
  const [query, setQuery] = useState('')
  const [saving, setSaving] = useState(false)
  const [restoring, setRestoring] = useState<RestoreRequest | null>(null)

  const all = pages.data?.pages.flatMap((p) => p.items) ?? []
  const shown = all.filter((s) => matchesResource(s, query))
  const enabled = pages.data?.pages[0]?.enabled
  const lastError = pages.data?.pages[0]?.last_error
  const refused =
    root === false ||
    (pages.error instanceof ApiError && pages.error.status === 403)

  const settingLink = (
    <Link
      to="/settings/security-runtime"
      search={{ q: 'time_machine' }}
      className={buttonVariants({ size: 'sm', variant: 'outline' })}
    >
      {t('disabled.action')}
    </Link>
  )

  function body() {
    if (refused)
      return (
        <EmptyState
          kind="permission"
          icon={<LockGlassIcon className="size-6" />}
          title={t('denied.title')}
          description={t('denied.body')}
        />
      )
    if (failed)
      return (
        <LoadError
          title={t('loadFailed')}
          error={new Error(t('accountFailed'))}
          onRetry={retry}
        />
      )
    if (pages.isError && !pages.data)
      return (
        <LoadError
          title={t('loadFailed')}
          error={pages.error}
          onRetry={() => void pages.refetch()}
        />
      )
    if (!pages.data) return <SkeletonLine />
    if (all.length === 0 && selectedId === undefined)
      return (
        <EmptyState
          icon={<RestoreGlassIcon className="size-6" />}
          title={t(enabled ? 'empty.title' : 'disabled.title')}
          description={t(enabled ? 'empty.body' : 'disabled.body')}
          action={
            enabled ? (
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  setSaving(true)
                }}
              >
                {t('save.open')}
              </Button>
            ) : (
              settingLink
            )
          }
        />
      )
    return (
      <div className="space-y-3">
        {enabled ? null : (
          <Alert>
            <AlertDescription className="flex flex-wrap items-center gap-2">
              {t('disabled.body')}
              {settingLink}
            </AlertDescription>
          </Alert>
        )}
        {pin.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {pin.error.message}
          </p>
        ) : null}
        <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,24rem)_minmax(0,1fr)]">
          <div className="min-w-0 space-y-3">
            <Input
              type="search"
              aria-label={t('search')}
              placeholder={t('search')}
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
              }}
            />
            {shown.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('noMatch')}</p>
            ) : (
              <SnapshotTimeline
                snapshots={shown}
                selectedId={selectedId}
                onSelect={onSelect}
                pinBusy={pin.isPending}
                onPin={(s) => {
                  pin.mutate({ id: s.id, pinned: !s.pinned })
                }}
              />
            )}
            {pages.hasNextPage ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={pages.isFetchingNextPage}
                onClick={() => void pages.fetchNextPage()}
              >
                {t('older')}
              </Button>
            ) : null}
          </div>
          <div
            className={cn(
              'min-w-0',
              selectedId !== undefined && 'order-first lg:order-none',
            )}
          >
            {selectedId === undefined ? (
              <p className="text-sm text-muted-foreground">{t('pick')}</p>
            ) : (
              <SnapshotDetail
                key={selectedId}
                id={selectedId}
                tab={tab}
                onTab={onTab}
                onClose={() => {
                  onSelect(undefined)
                }}
                onRestore={setRestoring}
              />
            )}
          </div>
        </div>
      </div>
    )
  }

  const recording = lastError ? (
    <Alert variant="destructive" className="mb-3">
      <TriangleAlertGlassIcon size="1.4em" aria-hidden="true" />
      <AlertDescription className="wrap-anywhere">
        {t('recordingFailed', {
          when: formatDateTime(new Date(lastError.at)),
          message: lastError.message,
        })}
      </AlertDescription>
    </Alert>
  ) : null

  return (
    <PageTemplate
      icon={<RestoreGlassIcon size="1.4em" />}
      title={t('title')}
      description={t('description')}
      actions={
        root === true && pages.data ? (
          <Button
            type="button"
            size="sm"
            onClick={() => {
              setSaving(true)
            }}
          >
            {t('save.open')}
          </Button>
        ) : null
      }
    >
      {refused ? null : recording}
      {body()}
      {saving ? (
        <SaveDialog
          onClose={() => {
            setSaving(false)
          }}
          onSaved={onSelect}
        />
      ) : null}
      {restoring ? (
        <RestoreDialog
          snapshotId={restoring.snapshotId}
          resources={restoring.resources}
          onClose={() => {
            setRestoring(null)
          }}
          onShowPoint={(id) => {
            setRestoring(null)
            onSelect(id)
          }}
        />
      ) : null}
    </PageTemplate>
  )
}

// ref: 08ccf2e101f4
