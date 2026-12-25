import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalShell } from '@/components/ui/modal-shell'
import { isStepUpRequired } from '../../queries/envProtection'
import {
  useReplaceReusedSecret,
  type ReuseReplaceResult,
} from '../../queries/secretReuse'
import { ReuseRows } from './ReuseRows'
import type { ReuseDialogProps } from './ShareReusedDialog'

/** Gives every copy of a group one new value, after showing which apps take it. */
export default function ReplaceReusedDialog({
  group,
  project,
  onStepUp,
  onClose,
}: ReuseDialogProps) {
  const { t } = useTranslation('secretReuse')
  const [value, setValue] = useState('')
  const [done, setDone] = useState<ReuseReplaceResult>()
  const plan = useReplaceReusedSecret()
  const apply = useReplaceReusedSecret()
  const { mutate: loadPlan } = plan

  const load = useCallback(() => {
    const run = () => {
      loadPlan(
        { group: group.id, project, dry_run: true },
        {
          onError: (err) => {
            if (isStepUpRequired(err)) onStepUp(run)
          },
        },
      )
    }
    run()
  }, [group.id, project, loadPlan, onStepUp])

  useEffect(() => {
    load()
  }, [load])

  const rows = (done ?? plan.data)?.rows ?? []
  const planned = rows.some((r) => r.status === 'planned')
  const error = apply.error ?? plan.error

  const onApply = () => {
    const hash = plan.data?.plan_hash
    const run = () => {
      apply.mutate(
        { group: group.id, project, dry_run: false, plan_hash: hash, value },
        {
          onSuccess: (result) => {
            setDone(result)
            setValue('')
            // Drops the value the mutation keeps as its variables.
            apply.reset()
          },
          onError: (err) => {
            if (isStepUpRequired(err)) onStepUp(run)
          },
        },
      )
    }
    run()
  }
  const close = () => {
    onClose(done !== undefined || apply.isError)
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('replaceDialog.title', { key: group.keys.join(', ') })}
      subtitle={t('replaceDialog.explain')}
      footer={
        done ? (
          <Button onClick={close}>{t('close')}</Button>
        ) : (
          <>
            <Button variant="outline" onClick={close}>
              {t('cancel')}
            </Button>
            <Button
              writeAction
              onClick={onApply}
              disabled={!planned || value === '' || apply.isPending}
            >
              {t('replaceDialog.apply')}
            </Button>
          </>
        )
      }
    >
      <div className="space-y-4 text-sm">
        {plan.isPending ? (
          <p role="status" className="text-muted-foreground">
            {t('planning')}
          </p>
        ) : null}
        <ReuseRows rows={rows} />
        {planned && !done ? (
          <div className="space-y-1.5">
            <Label htmlFor="reuse-new-value">{t('replaceDialog.value')}</Label>
            <Input
              id="reuse-new-value"
              type="password"
              autoComplete="new-password"
              value={value}
              onChange={(e) => {
                setValue(e.target.value)
              }}
            />
          </div>
        ) : null}
        {done?.rows.some((r) => r.status === 'replaced') ? (
          <p role="status">{t('replaceDialog.done')}</p>
        ) : null}
        {error && !isStepUpRequired(error) ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
      </div>
    </ModalShell>
  )
}

// ref: a4db32c8d7d3
