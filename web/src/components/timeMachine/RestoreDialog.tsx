import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SkeletonLine } from '@/components/kit'
import { IacPlanView, IacResultView } from '../IacPlanView'
import type { IacChange } from '../../queries/iac'
import { LoadError } from '../LoadError'
import {
  isStalePlanError,
  useRestore,
  useRestorePlan,
  useSnapshot,
} from '../../queries/timeMachine'
import { formatDateTime } from '../../lib/formatDate'
import { keptEntry } from './sentence'
import type { ResourceRef, RestoreNote } from '../../types/timeMachine'

const KNOWN_NOTES = [
  'data_not_included',
  'env_missing',
  'undo_restore',
] as const

// The plan never removes what was added since, so restore must say so.
function Kept({ changes }: Readonly<{ changes: IacChange[] }>) {
  const { t } = useTranslation('timeMachine')
  const rows = changes.filter((c) => c.kept?.length)
  if (rows.length === 0) return null
  return (
    <section className="space-y-1">
      <h3 className="text-sm font-medium">{t('restore.keptTitle')}</h3>
      <ul className="space-y-1 text-sm">
        {rows.map((c) => (
          <li key={`${c.kind}/${c.name}`} className="wrap-anywhere">
            <span className="font-medium">{c.name}</span>
            {': '}
            {(c.kept ?? [])
              .map((f) => {
                const entry = keptEntry(f.path)
                return entry
                  ? t(`restore.kept.${entry.kind}`, { value: entry.value })
                  : f.path
              })
              .join(', ')}
          </li>
        ))}
      </ul>
    </section>
  )
}

function NoteText({ note }: Readonly<{ note: RestoreNote }>) {
  const { t } = useTranslation('timeMachine')
  const code = KNOWN_NOTES.find((c) => c === note.code)
  const values = { name: note.name, key: note.detail ?? '' }
  return code
    ? t(`notes.${code}`, values)
    : t('notes.other', { name: note.name, detail: note.detail ?? note.code })
}

export function RestoreDialog({
  snapshotId,
  resources,
  onClose,
  onShowPoint,
}: Readonly<{
  snapshotId: number
  /** Empty means everything. */
  resources: ResourceRef[]
  onClose: () => void
  onShowPoint: (id: number) => void
}>) {
  const { t } = useTranslation('timeMachine')
  const plan = useRestorePlan(snapshotId, resources)
  const restore = useRestore(snapshotId)
  const at = useSnapshot(snapshotId).data?.at
  const when = at ? formatDateTime(new Date(at)) : null
  const [replanned, setReplanned] = useState(false)

  const data = plan.data
  const summary = data?.plan.summary
  const pending = summary ? summary.create + summary.update + summary.delete : 0
  const blocked = (summary?.error ?? 0) > 0
  const result = restore.data
  const notes = data?.notes ?? []
  const createdSince = data?.created_since ?? []
  const target = resources[0]
  const beforeId = result?.before_snapshot_id

  function confirm() {
    if (!data) return
    setReplanned(false)
    restore.mutate(
      { resources, hash: data.plan.hash },
      {
        onError: (error) => {
          if (!isStalePlanError(error)) return
          setReplanned(true)
          restore.reset()
          void plan.refetch()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      logo={<RestoreGlassIcon className="size-5" aria-hidden="true" />}
      title={
        target
          ? when
            ? t('restore.titleOneAt', { name: target.name, when })
            : t('restore.titleOne', { name: target.name })
          : when
            ? t('restore.titleAllAt', { when })
            : t('restore.titleAll')
      }
      subtitle={t('restore.subtitle')}
    >
      <div className="space-y-4">
        {replanned ? (
          <Alert>
            <AlertDescription role="status">
              {t('restore.replanned')}
            </AlertDescription>
          </Alert>
        ) : null}
        {result ? (
          <div className="space-y-3">
            <p role="status" className="text-sm font-medium">
              {t(result.failed > 0 ? 'restore.partly' : 'restore.done')}
            </p>
            {result.undone?.length ? (
              <p className="text-sm wrap-anywhere">
                {t('restore.undone', {
                  names: result.undone
                    .map((r) => `${r.kind}/${r.name}`)
                    .join(', '),
                })}
              </p>
            ) : null}
            <IacResultView results={result.results} />
            {beforeId !== undefined ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  onShowPoint(beforeId)
                }}
              >
                {t('restore.goBack')}
              </Button>
            ) : null}
          </div>
        ) : plan.isError ? (
          <LoadError
            title={t('restore.planFailed')}
            error={plan.error}
            onRetry={() => void plan.refetch()}
          />
        ) : !data || plan.isFetching ? (
          <div role="status" aria-label={t('restore.planning')}>
            <SkeletonLine />
          </div>
        ) : (
          <>
            {pending === 0 && !blocked ? (
              <p className="text-sm font-medium">{t('restore.matches')}</p>
            ) : null}
            <IacPlanView plan={data.plan} />
            <Kept changes={data.plan.changes} />
            {notes.length > 0 ? (
              <section className="space-y-1">
                <h3 className="text-sm font-medium">{t('restore.notes')}</h3>
                <ul className="list-disc space-y-1 pl-5 text-sm">
                  {notes.map((n) => (
                    <li
                      key={`${n.code}/${n.kind}/${n.name}/${n.detail ?? ''}`}
                      className="wrap-anywhere"
                    >
                      <NoteText note={n} />
                    </li>
                  ))}
                </ul>
              </section>
            ) : null}
            {createdSince.length > 0 ? (
              <section className="space-y-1">
                <h3 className="text-sm font-medium">{t('restore.stays')}</h3>
                <p className="font-mono text-xs wrap-anywhere text-muted-foreground">
                  {createdSince.map((r) => `${r.kind}/${r.name}`).join(', ')}
                </p>
              </section>
            ) : null}
          </>
        )}
        {restore.isError && !isStalePlanError(restore.error) ? (
          <p role="alert" className="text-sm wrap-anywhere text-destructive">
            {restore.error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t(result ? 'restore.close' : 'restore.cancel')}
        </Button>
        {!result && (pending > 0 || !data) ? (
          <Button
            type="button"
            disabled={!data || plan.isFetching || blocked || restore.isPending}
            onClick={confirm}
          >
            {restore.isPending ? t('restore.restoring') : t('restore.confirm')}
          </Button>
        ) : null}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 42edad6d900d
