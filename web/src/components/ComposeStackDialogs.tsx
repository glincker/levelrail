import { isHeld } from '../lib/heldAction'
import { PendingApprovalNotice } from './PendingApprovalNotice'
import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  RotateCcwGlassIcon,
  TrashGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  useComposeDown,
  useComposeRevision,
  useComposeRevisions,
  useRollbackCompose,
} from '../queries/composeStack'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { formatAge } from '../lib/format'
import { imageChanges, lineDiff } from '../lib/lineDiff'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ComposeLockNotice } from './ComposeLockNotice'
import type { ComposeStackService } from '../types/compose'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'

/** What applying the target revision changes compared with the current one. */
function RevisionChanges({
  appId,
  current,
  target,
}: {
  appId: string
  current?: number
  target?: number
}) {
  const { t } = useTranslation('compose')
  const from = useComposeRevision(appId, current)
  const to = useComposeRevision(appId, target)
  if (current === undefined || target === undefined) return null
  const error = from.error ?? to.error
  if (error) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('rollbackDiff.failed', { message: error.message })}
      </p>
    )
  }
  if (from.data?.compose === undefined || to.data?.compose === undefined) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('rollbackDiff.loading')}
      </p>
    )
  }
  const lines = lineDiff(from.data.compose, to.data.compose)
  if (lines?.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">{t('rollbackDiff.none')}</p>
    )
  }
  const images = imageChanges(from.data.compose, to.data.compose)
  const added = lines?.filter((l) => l.type === 'added').length ?? 0
  return (
    <div className="grid min-w-0 gap-2 text-sm">
      {images.length > 0 ? (
        <ul aria-label={t('rollbackDiff.images')} className="grid gap-1">
          {images.map(({ service, from: was, to: next }) => (
            <li key={service} className="font-mono text-xs break-all">
              {was && next
                ? t('rollbackDiff.image', { service, from: was, to: next })
                : next
                  ? t('rollbackDiff.imageAdded', { service, to: next })
                  : t('rollbackDiff.imageRemoved', { service, from: was })}
            </li>
          ))}
        </ul>
      ) : null}
      {lines === null ? (
        <p className="text-muted-foreground">{t('rollbackDiff.tooLarge')}</p>
      ) : (
        <details>
          <summary className="cursor-pointer text-muted-foreground">
            {t('rollbackDiff.lines', { added, removed: lines.length - added })}
          </summary>
          <pre className="mt-2 max-h-48 overflow-auto rounded-md border border-border bg-muted/30 p-2 font-mono text-xs">
            {lines.map((line, i) => (
              <div
                // Lines repeat and the list never reorders.
                key={i}
                className={
                  line.type === 'added'
                    ? 'text-tone-success'
                    : 'text-tone-danger'
                }
              >
                {line.type === 'added' ? '+ ' : '- '}
                {line.text}
              </div>
            ))}
          </pre>
        </details>
      )}
    </div>
  )
}

export function ComposeRollbackDialog({
  appId,
  currentRevision,
  services,
}: {
  appId: string
  currentRevision?: number
  services: ComposeStackService[]
}) {
  const { t } = useTranslation('compose')
  const [open, setOpen] = useState(false)
  const [picked, setPicked] = useState<string | null>(null)
  const revisions = useComposeRevisions(appId, open)
  const rollback = useRollbackCompose(appId)
  const earlier = (revisions.data ?? []).filter(
    (r) => r.revision !== currentRevision,
  )
  const target = picked ?? (earlier[0] ? String(earlier[0].revision) : null)

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <RotateCcwGlassIcon size="1.4em" />
        {t('rollback.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={t('rollback.title')}
        subtitle={t('rollback.description')}
        focusBody
      >
        <div className="grid gap-4">
          {revisions.isSuccess && earlier.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('rollback.none')}
            </p>
          ) : (
            <Field>
              <FieldLabel htmlFor="compose-rollback-revision">
                {t('rollback.revisionLabel')}
              </FieldLabel>
              <Select
                value={target}
                onValueChange={(v) => {
                  setPicked(v)
                }}
              >
                <SelectTrigger
                  id="compose-rollback-revision"
                  className="w-full"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {earlier.map((r) => (
                    <SelectItem key={r.revision} value={String(r.revision)}>
                      {t('rollback.revisionOption', {
                        revision: r.revision,
                        source: r.source,
                        when: formatAge(r.created_at),
                      })}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          )}
          {open ? (
            <RevisionChanges
              appId={appId}
              current={currentRevision}
              target={target ? Number(target) : undefined}
            />
          ) : null}
          <ComposeLockNotice services={services} />
          {isHeld(rollback.error) ? (
            <PendingApprovalNotice />
          ) : rollback.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{rollback.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              disabled={!target || rollback.isPending}
              onClick={() => {
                rollback.mutate(Number(target), {
                  onSuccess: (res) => {
                    toast.add({
                      title: t('rollback.done', {
                        revision: res.rolled_back_to,
                      }),
                      type: 'success',
                    })
                    setOpen(false)
                  },
                })
              }}
            >
              {rollback.isPending
                ? t('rollback.working')
                : t('rollback.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

export function ComposeStopServiceDialog({
  service,
  dependents,
  onOpenChange,
  onConfirm,
}: {
  service: string | null
  dependents: string[]
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
}) {
  const { t } = useTranslation('compose')
  return (
    <ConfirmDialog
      open={service !== null}
      onOpenChange={onOpenChange}
      title={t('serviceActions.stopTitle', { service: service ?? '' })}
      description={t('serviceActions.stopDescription')}
      consequences={
        dependents.length > 0
          ? [
              t('serviceActions.stopDependents', {
                names: dependents.join(', '),
              }),
            ]
          : undefined
      }
      confirmLabel={t('serviceActions.stopConfirm')}
      tone="destructive"
      onConfirm={onConfirm}
    />
  )
}

export function ComposeDownDialog({
  appId,
  services,
}: {
  appId: string
  services?: ComposeStackService[]
}) {
  const { t } = useTranslation('compose')
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [removeVolumes, setRemoveVolumes] = useState(false)
  const down = useComposeDown(appId)
  // The stack reports mounts as "name:path".
  const volumes = [
    ...new Set(
      (services ?? []).flatMap((s) =>
        (s.volumes ?? []).map((v) => v.split(':')[0] ?? v),
      ),
    ),
  ]

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="destructive"
        onClick={() => {
          setRemoveVolumes(false)
          down.reset()
          setOpen(true)
        }}
      >
        <TrashGlassIcon size="1.4em" />
        {t('down.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={t('down.title', { app: appId })}
        subtitle={t('down.description')}
        focusBody
      >
        <div className="grid gap-4">
          <Field orientation="horizontal">
            <Checkbox
              id="compose-down-volumes"
              checked={removeVolumes}
              onCheckedChange={(checked) => {
                setRemoveVolumes(checked === true)
              }}
            />
            <FieldLabel htmlFor="compose-down-volumes">
              {t('down.removeVolumes')}
            </FieldLabel>
          </Field>
          {services ? (
            <p
              className={
                removeVolumes && volumes.length > 0
                  ? 'text-sm break-all text-destructive'
                  : 'text-sm break-all text-muted-foreground'
              }
            >
              {volumes.length === 0
                ? t('down.noVolumes')
                : t(removeVolumes ? 'down.willDelete' : 'down.willKeep', {
                    volumes: volumes.join(', '),
                  })}
            </p>
          ) : null}
          {down.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{down.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOpen(false)
              }}
            >
              {t('down.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={down.isPending}
              onClick={() => {
                down.mutate(removeVolumes, {
                  onSuccess: (res) => {
                    toast.add({
                      title: t('down.done', { count: res.removed.length }),
                      description: res.volumes_kept?.length
                        ? t('down.volumesKept', {
                            volumes: res.volumes_kept.join(', '),
                          })
                        : undefined,
                      type: 'success',
                    })
                    setOpen(false)
                    void navigate({ to: '/apps' })
                  },
                })
              }}
            >
              {down.isPending ? t('down.working') : t('down.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
