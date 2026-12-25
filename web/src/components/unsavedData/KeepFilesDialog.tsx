import { useId, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  keepPlanQueryOptions,
  useKeepFiles,
  type KeepPlan,
  type UnsavedData,
} from '../../queries/unsavedData'
import { FolderFacts } from './FolderFacts'
import { KeepRunStatus } from './KeepRunStatus'
import { sizeText, whereText } from './unsavedText'

/** Shows what keeping the files does, then follows the copy it started. */
export default function KeepFilesDialog({
  data,
  onClose,
}: {
  data: UnsavedData
  onClose: () => void
}) {
  const { t } = useTranslation('unsavedData')
  const lossId = useId()
  const [folders] = useState(data.folders ?? [])
  const [left, setLeft] = useState<string[]>([])
  const [names, setNames] = useState<Record<string, string>>({})
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const [accepted, setAccepted] = useState(false)
  const keep = useKeepFiles(data.app)

  const chosen = folders.filter((f) => !left.includes(f.path))
  const asIs = left.length === 0 && Object.keys(names).length === 0
  const plan = useQuery({
    ...keepPlanQueryOptions(data.app, {
      folders: asIs
        ? []
        : chosen.map((f) => ({ path: f.path, volume: names[f.path] ?? '' })),
      leaveOthers: left.length > 0,
    }),
    enabled: chosen.length > 0 && !keep.isSuccess,
    placeholderData: keepPreviousData,
  })
  const shown = plan.data
  const started = keep.data?.run
  // Only this dialog's own copy counts, never the record of an earlier one.
  const run = started && data.run?.id === started.id ? data.run : started

  const lost = shown?.plan.lost ?? []
  const typing = Object.keys(drafts).length > 0
  const ready =
    shown !== undefined &&
    !plan.isError &&
    !keep.isError &&
    !plan.isFetching &&
    !typing &&
    chosen.length > 0 &&
    (lost.length === 0 || accepted)
  const failure = keep.error ?? plan.error

  const commitName = (path: string) => {
    const next = drafts[path]
    if (next === undefined) return
    setDrafts((old) =>
      Object.fromEntries(Object.entries(old).filter(([p]) => p !== path)),
    )
    setNames((old) => ({ ...old, [path]: next.trim() }))
    keep.reset()
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !keep.isPending) onClose()
      }}
      size="md"
      title={t('dialog.title')}
      subtitle={data.app}
      footerStatus={
        shown && !run
          ? t('dialog.space', {
              need: sizeText(t, shown.plan.need_bytes, false),
              free: sizeText(t, shown.plan.free_bytes, false),
            })
          : undefined
      }
      focusBody
    >
      <div className="grid gap-4 text-sm">
        {run ? (
          <KeepRunStatus app={data.app} run={run} />
        ) : (
          <>
            <ul className="divide-y divide-border rounded-lg border">
              {folders.map((f) => {
                const kept = !left.includes(f.path)
                const planned = shown?.plan.folders.find(
                  (p) => p.path === f.path,
                )
                return (
                  <li key={f.path} className="space-y-2 p-3">
                    <div className="flex items-start gap-2">
                      <Checkbox
                        className="mt-0.5"
                        checked={kept}
                        disabled={keep.isPending}
                        aria-label={t('dialog.keepFolder', { path: f.path })}
                        onCheckedChange={(next) => {
                          setAccepted(false)
                          keep.reset()
                          setLeft((old) =>
                            next === true
                              ? old.filter((p) => p !== f.path)
                              : [...old, f.path],
                          )
                        }}
                      />
                      <FolderFacts folder={f} />
                    </div>
                    {kept ? (
                      <label className="flex items-center gap-2 pl-6 text-xs">
                        <span className="shrink-0 text-muted-foreground">
                          {t('dialog.volume')}
                        </span>
                        <Input
                          className="h-8 font-mono"
                          value={
                            drafts[f.path] ??
                            (names[f.path] || planned?.volume || '')
                          }
                          spellCheck={false}
                          autoComplete="off"
                          disabled={keep.isPending}
                          onChange={(e) => {
                            const value = e.target.value
                            setDrafts((old) => ({ ...old, [f.path]: value }))
                          }}
                          onBlur={() => commitName(f.path)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter') commitName(f.path)
                          }}
                        />
                      </label>
                    ) : null}
                  </li>
                )
              })}
            </ul>
            {plan.isPending && chosen.length > 0 ? (
              <ListSkeleton rows={2} />
            ) : null}
            {failure ? (
              <Alert variant="destructive">
                <AlertDescription>
                  <p>{failure.message}</p>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      keep.reset()
                      setAccepted(false)
                      void plan.refetch()
                    }}
                  >
                    {t('dialog.readAgain')}
                  </Button>
                </AlertDescription>
              </Alert>
            ) : null}
            {shown && lost.length > 0 ? (
              <Alert variant="destructive">
                <AlertDescription>
                  <p>{t('dialog.lost', { where: whereText(t, lost) })}</p>
                  <ul className="text-xs">
                    {lost.map((f) => (
                      <li key={f.path} className="break-all font-mono">
                        {f.path}
                      </li>
                    ))}
                  </ul>
                  <label htmlFor={lossId} className="flex items-center gap-2">
                    <Checkbox
                      id={lossId}
                      checked={accepted}
                      onCheckedChange={(next) => setAccepted(next === true)}
                    />
                    {t('dialog.acceptLoss')}
                  </label>
                </AlertDescription>
              </Alert>
            ) : null}
            {shown ? <PlanDetails plan={shown.plan} /> : null}
          </>
        )}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={keep.isPending}
            onClick={onClose}
          >
            {t('dialog.close')}
          </Button>
          {!run ? (
            <Button
              type="button"
              writeAction
              disabled={!ready || keep.isPending}
              onClick={() => {
                if (shown) keep.mutate(shown)
              }}
            >
              {t('dialog.confirm')}
            </Button>
          ) : null}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

function PlanDetails({ plan }: { plan: KeepPlan }) {
  const { t } = useTranslation('unsavedData')
  const now = plan.volumes_now ?? []
  return (
    <div className="space-y-3">
      <p className="break-words text-xs text-muted-foreground">
        {now.length === 0
          ? t('dialog.noVolumes')
          : t('dialog.volumesNow', {
              list: now.map((v) => `${v.name} (${v.path})`).join(', '),
            })}
      </p>
      <ul className="list-disc space-y-1 pl-5">
        {(plan.notes ?? []).map((n) => (
          <li key={n.code}>
            {t(`note.${n.code}`, {
              count:
                n.code === 'pending_changes'
                  ? plan.pending_changes
                  : plan.other_files,
              keys: (plan.pending_keys ?? []).join('; '),
              defaultValue: n.message,
            })}
          </li>
        ))}
      </ul>
      {(plan.declare ?? []).map((d) => (
        <div key={d.file}>
          <p className="font-mono text-xs text-muted-foreground">{d.file}</p>
          <pre className="overflow-x-auto rounded-md bg-muted p-2 text-xs">
            {d.text}
          </pre>
        </div>
      ))}
    </div>
  )
}

// ref: 3fb42e46a508
