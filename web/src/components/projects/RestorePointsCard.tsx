import { useState } from 'react'
import { formatDateTime } from '@/lib/formatDate'
import { useTranslation } from 'react-i18next'
import {
  ArchiveRestoreGlassIcon,
  DatabaseGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import {
  isRestorePointBusy,
  useCreateRestorePoint,
  useDeleteRestorePoint,
  useRestorePoints,
  useRestoreRestorePoint,
  type RestorePoint,
} from '../../queries/projectRestorePoints'
import { RestoreScheduleRow } from './RestoreScheduleRow'

function statusVariant(status: string) {
  if (status === 'ready' || status === 'succeeded') return 'success' as const
  if (status === 'failed') return 'destructive' as const
  if (status === 'partial') return 'warning' as const
  return 'muted' as const
}

export function RestorePointsCard({
  projectId,
  projectName,
}: Readonly<{ projectId: string; projectName: string }>) {
  const { t } = useTranslation('projectRestorePoints')
  const list = useRestorePoints(projectId)
  const create = useCreateRestorePoint(projectId)
  const restore = useRestoreRestorePoint(projectId)
  const remove = useDeleteRestorePoint(projectId)
  const [label, setLabel] = useState('')
  const [target, setTarget] = useState<RestorePoint | null>(null)
  const [deleting, setDeleting] = useState<RestorePoint | null>(null)
  const points = list.data ?? []
  const error = create.error ?? restore.error ?? remove.error ?? list.error

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ArchiveRestoreGlassIcon className="size-4" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      </CardHeader>
      <CardContent className="space-y-3">
        <RestoreScheduleRow projectId={projectId} />
        <form
          className="flex items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate(label.trim(), { onSuccess: () => setLabel('') })
          }}
        >
          <Input
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            placeholder={t('labelPlaceholder')}
            aria-label={t('labelPlaceholder')}
          />
          <Button type="submit" size="sm" disabled={create.isPending}>
            {create.isPending ? t('creating') : t('create')}
          </Button>
        </form>
        {error ? (
          <p role="alert" className="text-xs text-tone-danger">
            {error.message}
          </p>
        ) : null}
        {points.length === 0 && !list.isPending ? (
          <p className="text-xs text-muted-foreground">{t('empty')}</p>
        ) : null}
        <ul className="divide-y divide-border">
          {points.map((p) => (
            <li key={p.id} className="flex flex-wrap items-center gap-2 py-2">
              <Badge variant={statusVariant(p.status)}>
                {t(`status.${p.status}`, { defaultValue: p.status })}
              </Badge>
              <span className="text-sm">{p.label || p.id}</span>
              <span className="text-xs text-muted-foreground">
                {formatDateTime(p.created_at)}
              </span>
              <span className="flex items-center gap-1 text-xs text-muted-foreground">
                <DatabaseGlassIcon className="size-3" aria-hidden="true" />
                {t('items', { count: p.items.length })}
              </span>
              {p.restore_status ? (
                <Badge variant={statusVariant(p.restore_status)}>
                  {t('restoreStatus', {
                    status: t(`status.${p.restore_status}`, {
                      defaultValue: p.restore_status,
                    }),
                  })}
                </Badge>
              ) : null}
              <span className="ml-auto flex items-center gap-1">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={
                    isRestorePointBusy(p) ||
                    (p.status !== 'ready' && p.status !== 'partial')
                  }
                  onClick={() => setTarget(p)}
                >
                  {t('restore')}
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t('delete')}
                  disabled={isRestorePointBusy(p) || remove.isPending}
                  onClick={() => setDeleting(p)}
                >
                  <TrashGlassIcon className="size-4" aria-hidden="true" />
                </Button>
              </span>
            </li>
          ))}
        </ul>
      </CardContent>
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open) setDeleting(null)
        }}
        title={t('deleteTitle')}
        description={t(
          deleting?.items.length
            ? 'deleteDescription'
            : 'deleteDescriptionEmpty',
          { date: deleting ? formatDateTime(deleting.created_at) : '' },
        )}
        consequences={deleting?.items.map((i) =>
          [i.kind, i.name, i.volume].filter(Boolean).join(' '),
        )}
        confirmLabel={t('delete')}
        tone="destructive"
        onConfirm={() => {
          if (deleting) remove.mutate(deleting.id)
          setDeleting(null)
        }}
      />
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) setTarget(null)
        }}
        title={t('restoreTitle')}
        description={t('restoreDescription')}
        consequences={[t('restoreStops'), t('restoreSafety')]}
        confirmLabel={t('restore')}
        pendingLabel={t('restoring')}
        tone="destructive"
        requireTyped={projectName}
        pending={restore.isPending}
        onConfirm={() => {
          if (!target) return
          restore.mutate(
            {
              id: target.id,
              confirm: projectName,
              allowPartial: target.status === 'partial',
            },
            { onSuccess: () => setTarget(null) },
          )
        }}
      />
    </Card>
  )
}

// ref: a106b0a3ec9f
