import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast, toastAction } from '@/components/ui/toast'
import { useNavigate } from '@tanstack/react-router'
import { LoadError } from '@/components/LoadError'
import { isHiddenLoadError } from '../../lib/apiError'
import {
  useRecentlyDeleted,
  usePurgeRecentlyDeleted,
  useRestoreRecentlyDeleted,
  type RecentlyDeletedKind,
} from '../../queries/recentlyDeleted'
import { formatDate } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Inline rows stay capped so a long list never lengthens the page; Show all opens a dialog.
const SHOWN = 4

// Hidden while nothing was deleted inside the undo window.
export function RecentlyDeletedCard({
  kind,
}: Readonly<{ kind?: RecentlyDeletedKind }>) {
  const { t } = useTranslation(['lifecycle', 'common'])
  const navigate = useNavigate()
  const { data: entries, error, refetch } = useRecentlyDeleted()
  const data = kind ? entries?.filter((e) => e.kind === kind) : entries
  const restore = useRestoreRecentlyDeleted()
  const purge = usePurgeRecentlyDeleted()
  const [purging, setPurging] = useState<string | null>(null)
  const [allOpen, setAllOpen] = useState(false)
  if (!entries && error && !isHiddenLoadError(error)) {
    return (
      <LoadError
        title={t('recentlyDeleted.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (!data || data.length === 0) return null
  const renderRow = (entry: (typeof data)[number]) => (
    <li
      key={`${entry.kind}/${entry.name}`}
      className="flex flex-wrap items-center justify-between gap-2 py-2"
    >
      <div className="min-w-0">
        <p className="truncate text-sm font-medium text-foreground">
          <ClipReveal text={entry.name} />
          {entry.name}
        </p>
        <p className="text-xs text-muted-foreground">
          {t(`recentlyDeleted.kind.${entry.kind}`)}
          {' · '}
          {t('recentlyDeleted.expires', {
            date: formatDate(new Date(entry.expires_at)),
          })}
          {entry.last_backup ? ` · ${t('recentlyDeleted.withBackup')}` : ''}
        </p>
      </div>
      <Button
        size="sm"
        variant="outline"
        disabled={restore.isPending}
        onClick={() => {
          restore.mutate(entry, {
            onSuccess: ({ pending }) => {
              if (pending) {
                toast.add({
                  title: t('recentlyDeleted.restoreHeld', { name: entry.name }),
                  type: 'info',
                  actionProps: toastAction(t('common:held.link'), () => {
                    void navigate({ to: '/approvals' })
                  }),
                })
                return
              }
              toast.add({
                title: t('recentlyDeleted.restored', {
                  name: entry.name,
                }),
                type: 'success',
              })
            },
            onError: (err) => {
              toast.add({
                title: t('recentlyDeleted.restoreFailed', {
                  name: entry.name,
                  message: err.message,
                }),
                type: 'error',
              })
            },
          })
        }}
      >
        {restore.isPending
          ? t('recentlyDeleted.restoring')
          : t('recentlyDeleted.restore')}
      </Button>
      {entry.kind === 'app' ? (
        <Button
          size="sm"
          variant="outline"
          onClick={() => setPurging(entry.name)}
        >
          {t('recentlyDeleted.purge')}
        </Button>
      ) : null}
    </li>
  )
  // Closes by itself once purges leave nothing to expand.
  const showDialog = allOpen && data.length > SHOWN
  const confirm = (
    <ConfirmDialog
      open={purging !== null}
      onOpenChange={(open) => {
        if (!open) {
          setPurging(null)
          purge.reset()
        }
      }}
      title={t('recentlyDeleted.purgeTitle', { name: purging ?? '' })}
      description={t('recentlyDeleted.purgeBody')}
      tone="destructive"
      requireTyped={purging ?? undefined}
      confirmLabel={t('recentlyDeleted.purge')}
      pendingLabel={t('recentlyDeleted.purging')}
      pending={purge.isPending}
      error={purge.error?.message ?? null}
      onConfirm={() => {
        if (purging === null) return
        const name = purging
        purge.mutate(
          { name },
          {
            onSuccess: () => {
              setPurging(null)
              toast.add({
                title: t('recentlyDeleted.purged', { name }),
                type: 'success',
              })
            },
          },
        )
      }}
    />
  )
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('recentlyDeleted.title')}</CardTitle>
        <p className="text-sm text-muted-foreground">
          {t('recentlyDeleted.description')}
        </p>
      </CardHeader>
      <CardContent>
        <ul
          aria-label={t('recentlyDeleted.tableLabel')}
          className="divide-y divide-border"
        >
          {data.slice(0, SHOWN).map(renderRow)}
        </ul>
        {data.length > SHOWN ? (
          <Button
            size="sm"
            variant="ghost"
            className="mt-2"
            onClick={() => setAllOpen(true)}
          >
            {t('recentlyDeleted.showAll', { count: data.length })}
          </Button>
        ) : null}
        <ModalShell
          open={showDialog}
          onOpenChange={setAllOpen}
          size="md"
          focusBody
        >
          <div className="grid gap-4">
            <ModalHeader>
              <DialogTitle>{t('recentlyDeleted.title')}</DialogTitle>
            </ModalHeader>
            <ul
              aria-label={t('recentlyDeleted.tableLabel')}
              className="max-h-[60vh] divide-y divide-border overflow-y-auto"
            >
              {data.map(renderRow)}
            </ul>
            {confirm}
          </div>
        </ModalShell>
        {showDialog ? null : confirm}
      </CardContent>
    </Card>
  )
}
