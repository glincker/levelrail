import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import {
  useEnvRevisionDiff,
  useEnvRevisions,
  useRestoreEnvRevision,
  type EnvRevisionDiff,
} from '../../queries/envRevisions'
import { StepUpDialog } from './StepUpDialog'

const DIFF_ROWS = [
  { field: 'added', sign: '+', tone: 'text-tone-success' },
  { field: 'removed', sign: '-', tone: 'text-destructive' },
  { field: 'changed', sign: '~', tone: 'text-tone-warning' },
] as const

function DiffList({ diff }: { diff: EnvRevisionDiff }) {
  const { t } = useTranslation('envEditor', { keyPrefix: 'revisions' })
  const rows = DIFF_ROWS.flatMap((row) =>
    diff[row.field].map((name) => ({ ...row, name })),
  )
  if (rows.length === 0) {
    return diff.changed_hidden || diff.unreadable ? null : (
      <p className="text-sm text-muted-foreground">{t('same')}</p>
    )
  }
  return (
    <ul className="max-h-48 overflow-auto rounded-md border bg-muted/40 p-2 font-mono text-xs">
      {rows.map((r) => (
        <li key={`${r.field}:${r.name}`} className={r.tone}>
          <span aria-hidden>{r.sign} </span>
          <span className="sr-only">{t(`diff.${r.field}`)} </span>
          {r.name}
        </li>
      ))}
    </ul>
  )
}

/** EnvRevisionsSection restores a saved variable set after showing which names move. */
export function EnvRevisionsSection({ appName }: { appName: string }) {
  const { t } = useTranslation('envEditor', { keyPrefix: 'revisions' })
  const revisions = useEnvRevisions(appName)
  const restore = useRestoreEnvRevision(appName)
  const [target, setTarget] = useState<number | null>(null)
  const [verifying, setVerifying] = useState(false)
  const latest = revisions.data?.[0]?.rev ?? 0
  const diff = useEnvRevisionDiff(appName, latest, target)

  // Reading revisions needs read:sensitive, so stay quiet when refused.
  const earlier = revisions.data?.slice(1) ?? []
  if (earlier.length === 0) return null

  const close = () => {
    setTarget(null)
    restore.reset()
  }

  return (
    <div className="space-y-2">
      <h3 className="flex items-center gap-2 text-sm font-medium">
        <RestoreGlassIcon className="size-5" aria-hidden />
        {t('title')}
      </h3>
      <ul className="max-h-56 divide-y overflow-auto">
        {earlier.map((r) => (
          <li
            key={r.rev}
            className="flex flex-wrap items-center justify-between gap-2 py-1.5 text-sm"
          >
            <span>
              <span className="font-medium">
                {t('version', { rev: r.rev })}
              </span>{' '}
              <span className="text-muted-foreground">
                {t('count', { count: r.names.length })}
                {r.actor !== '' ? `, ${r.actor}` : ''},{' '}
                {formatDateTime(new Date(r.at))}
              </span>
            </span>
            <Button
              size="sm"
              variant="outline"
              writeAction
              aria-label={t('restoreVersion', { rev: r.rev })}
              onClick={() => setTarget(r.rev)}
            >
              {t('restore')}
            </Button>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={target !== null && !verifying}
        onOpenChange={(open) => {
          if (!open) close()
        }}
        title={t('confirmTitle', { rev: target ?? 0 })}
        description={t('confirmBody')}
        confirmLabel={t('restore')}
        pendingLabel={t('restoring')}
        requireTyped={appName}
        tone="destructive"
        pending={restore.isPending}
        confirmDisabled={!diff.data}
        error={restore.error?.message ?? diff.error?.message}
        onConfirm={() => {
          if (target === null) return
          restore.mutate(target, {
            onSuccess: () => {
              toast.add({
                title: t('restored', { rev: target }),
                type: 'success',
              })
              close()
            },
          })
        }}
      >
        {diff.data ? (
          <div className="space-y-2">
            <DiffList diff={diff.data} />
            {diff.data.changed_hidden ? (
              <p className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                {t('hidden')}
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => setVerifying(true)}
                >
                  {t('showChanged')}
                </Button>
              </p>
            ) : null}
            {diff.data.unreadable ? (
              <p className="text-xs text-muted-foreground">{t('unreadable')}</p>
            ) : null}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">{t('comparing')}</p>
        )}
      </ConfirmDialog>
      <StepUpDialog
        scope={verifying ? { action: 'reveal', app: appName } : null}
        description={t('stepUp', { app: appName })}
        onVerified={() => {
          setVerifying(false)
          void diff.refetch()
        }}
        onCancel={() => setVerifying(false)}
      />
    </div>
  )
}

// ref: 6be116749ef3
