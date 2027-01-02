import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import {
  useBackupTargetsOptional,
  useMoveBackupTarget,
  type BackupTargetMovePlan,
} from '../queries/backupTargets'
import type { BackupTarget } from '../types/backupTarget'
import { LoadError } from './LoadError'

export function MoveBackupTargetDialog({ target }: { target: BackupTarget }) {
  const { t } = useTranslation('common')
  const [open, setOpen] = useState(false)

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('moveBackupTarget.trigger', { defaultValue: 'Move schedules' })}
      </Button>
      {open ? (
        <ModalShell
          open
          onOpenChange={setOpen}
          size="md"
          title={t('moveBackupTarget.title', {
            defaultValue: 'Move everything from "{{name}}"',
            name: target.name,
          })}
          focusBody
        >
          <MoveBody
            target={target}
            onClose={() => {
              setOpen(false)
            }}
          />
        </ModalShell>
      ) : null}
    </>
  )
}

function MoveBody({
  target,
  onClose,
}: {
  target: BackupTarget
  onClose: () => void
}) {
  const { t } = useTranslation('common')
  const targets = useBackupTargetsOptional()
  const move = useMoveBackupTarget()
  // Separate from the preview so its error survives a re-run of the preview.
  const commit = useMoveBackupTarget()
  const [to, setTo] = useState('')
  const [plan, setPlan] = useState<BackupTargetMovePlan | null>(null)
  const moving = plan
    ? [...plan.databases, ...plan.volumes, ...plan.compose]
    : []

  const others = (targets.data ?? []).filter((o) => o.id !== target.id)

  const loadPlan = (next: string) => {
    setPlan(null)
    move.reset()
    if (next) {
      move.mutate(
        { id: target.id, to: next, dry_run: true },
        { onSuccess: setPlan },
      )
    }
  }

  const preview = (next: string) => {
    setTo(next)
    commit.reset()
    loadPlan(next)
  }

  const apply = () => {
    if (!plan) return
    commit.mutate(
      { id: target.id, to, plan_hash: plan.plan_hash },
      {
        onSuccess: () => {
          toast.add({
            title: t('moveBackupTarget.success', {
              defaultValue: 'Backup schedules moved.',
            }),
            type: 'success',
          })
          onClose()
        },
        onError: (error) => {
          // 409: the plan is stale, so its hash can never be accepted.
          if (error.status === 409) loadPlan(to)
        },
      },
    )
  }

  const problem =
    plan?.probe_error ?? commit.error?.message ?? move.error?.message

  return (
    <div className="flex flex-col gap-3 text-sm">
      <div className="flex flex-col gap-1">
        <span id="move-backup-target-to">
          {t('moveBackupTarget.destination', { defaultValue: 'Move to' })}
        </span>
        <Select
          value={to}
          onValueChange={(value) => {
            preview(typeof value === 'string' ? value : '')
          }}
        >
          <SelectTrigger aria-labelledby="move-backup-target-to">
            <SelectValue>
              {others.find((o) => o.id === to)?.name ??
                t('moveBackupTarget.pick', { defaultValue: 'Pick a target' })}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            {others.map((o) => (
              <SelectItem key={o.id} value={o.id}>
                {o.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {targets.isError ? (
        <LoadError
          error={targets.error}
          onRetry={() => void targets.refetch()}
        />
      ) : null}
      <div aria-live="polite" className="flex flex-col gap-3 empty:hidden">
        {plan ? (
          <>
            <section>
              <h3 className="font-medium">
                {t('moveBackupTarget.moves', { defaultValue: 'Moves' })} (
                {moving.length})
              </h3>
              <p className="break-words">{moving.join(', ')}</p>
            </section>
            {plan.stays.length > 0 ? (
              <section>
                <h3 className="font-medium">
                  {t('moveBackupTarget.stays', {
                    defaultValue: 'Stays on this target',
                  })}
                </h3>
                <ul>
                  {plan.stays.map((s) => (
                    <li key={s.kind} className="break-words">
                      {s.kind} ({s.count}): {s.names.join(', ')}
                    </li>
                  ))}
                </ul>
              </section>
            ) : null}
          </>
        ) : null}
      </div>
      {problem ? (
        <p role="alert" className="text-destructive">
          {problem}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('moveBackupTarget.cancel', { defaultValue: 'Cancel' })}
        </Button>
        <Button
          type="button"
          disabled={
            !plan ||
            !!plan.probe_error ||
            !moving.length ||
            move.isPending ||
            commit.isPending
          }
          onClick={apply}
        >
          {t('moveBackupTarget.confirm', { defaultValue: 'Move' })}
        </Button>
      </ModalFooter>
    </div>
  )
}

// ref: e020de9ed3a8
