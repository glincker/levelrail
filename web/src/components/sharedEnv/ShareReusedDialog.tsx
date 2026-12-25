import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { ModalShell } from '@/components/ui/modal-shell'
import { isStepUpRequired } from '../../queries/envProtection'
import {
  useShareReusedSecret,
  type ReuseGroup,
  type ReusePlace,
} from '../../queries/secretReuse'
import { SharedSecretRotation } from '../env/SharedSecretRotation'
import { ReuseRows } from './ReuseRows'
import { useReuseReason } from './reuseReason'

export interface ReuseDialogProps {
  group: ReuseGroup
  project: string
  /** Asks who is there again, then runs retry. */
  onStepUp: (retry: () => void) => void
  /** changed is true when something was written. */
  onClose: (changed: boolean) => void
}

/** Shows what one shared secret would do to each app, then applies exactly that plan. */
export default function ShareReusedDialog({
  group,
  project,
  onStepUp,
  onClose,
}: ReuseDialogProps) {
  const { t } = useTranslation('secretReuse')
  const reason = useReuseReason()
  const places = group.places.filter((p) => !p.blocked)
  const [place, setPlace] = useState<ReusePlace | undefined>(places[0])
  const [allowNew, setAllowNew] = useState(false)
  const plan = useShareReusedSecret()
  const apply = useShareReusedSecret()
  const { mutate: loadPlan } = plan

  const load = useCallback(
    (at: ReusePlace) => {
      const run = () => {
        loadPlan(
          {
            group: group.id,
            project,
            to: { kind: at.kind, id: at.id },
            key: at.key,
            dry_run: true,
          },
          {
            onError: (err) => {
              if (isStepUpRequired(err)) onStepUp(run)
            },
          },
        )
      }
      run()
    },
    [group.id, project, loadPlan, onStepUp],
  )

  useEffect(() => {
    if (place) load(place)
  }, [place, load])

  const done = apply.data?.place
  const shown = done ?? plan.data?.place
  const newApps = done ? [] : (shown?.new_apps ?? [])
  const ready =
    shown !== undefined && !shown.blocked && (newApps.length === 0 || allowNew)

  const onApply = () => {
    if (!place || !plan.data) return
    const hash = plan.data.plan_hash
    const run = () => {
      apply.mutate(
        {
          group: group.id,
          project,
          to: { kind: place.kind, id: place.id },
          key: place.key,
          dry_run: false,
          plan_hash: hash,
          allow_new_apps: allowNew,
        },
        {
          onError: (err) => {
            if (isStepUpRequired(err)) onStepUp(run)
          },
        },
      )
    }
    run()
  }

  const error = apply.error ?? plan.error
  const close = () => {
    onClose(apply.isSuccess || apply.isError)
  }
  const kept = done?.rows.some(
    (r) => r.status === 'failed' || r.status === 'kept',
  )

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
      size="md"
      title={t('shareDialog.title', { key: place?.key ?? group.keys[0] })}
      subtitle={t('shareDialog.explain')}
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
              disabled={!ready || plan.isPending || apply.isPending}
            >
              {t('share')}
            </Button>
          </>
        )
      }
    >
      <div className="space-y-4 text-sm">
        {places.length > 1 && !done ? (
          <div
            role="group"
            aria-label={t('shareDialog.place')}
            className="flex flex-wrap items-center gap-2"
          >
            <span className="text-muted-foreground">
              {t('shareDialog.place')}
            </span>
            {places.map((p) => (
              <Button
                key={`${p.kind}:${p.id}:${p.key}`}
                size="sm"
                variant={p === place ? 'secondary' : 'outline'}
                aria-pressed={p === place}
                disabled={apply.isPending}
                onClick={() => {
                  setAllowNew(false)
                  setPlace(p)
                }}
              >
                {t(`shareDialog.${p.kind}`, { name: p.name })}
                {group.keys.length > 1 ? ` · ${p.key}` : ''}
              </Button>
            ))}
          </div>
        ) : null}
        {plan.isPending ? (
          <p role="status" className="text-muted-foreground">
            {t('planning')}
          </p>
        ) : null}
        {shown ? <ReuseRows rows={shown.rows} /> : null}
        {shown?.blocked ? (
          <p className="text-destructive">
            {reason(shown.blocked, shown.blocked_by)}
          </p>
        ) : null}
        {shown && !done && !shown.blocked && !shown.exists ? (
          <p className="text-muted-foreground">{t('shareDialog.previews')}</p>
        ) : null}
        {newApps.length > 0 ? (
          <div className="space-y-2">
            <p className="break-words">
              {t('shareDialog.newApps', { apps: newApps.join(', ') })}
            </p>
            <div className="flex items-center gap-2">
              <Checkbox
                id="reuse-allow-new"
                checked={allowNew}
                onCheckedChange={(v) => {
                  setAllowNew(v)
                }}
              />
              <Label htmlFor="reuse-allow-new">
                {t('shareDialog.confirmNew')}
              </Label>
            </div>
          </div>
        ) : null}
        {done ? (
          <div role="status" className="space-y-2">
            <p>
              {t(done.exists ? 'shareDialog.done' : 'shareDialog.noneMoved', {
                key: done.key,
              })}
            </p>
            {kept ? <p>{t('shareDialog.someKept')}</p> : null}
            {done.exists ? (
              <SharedSecretRotation
                scope={done.kind}
                id={done.id}
                secretKey={done.key}
              />
            ) : null}
          </div>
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

// ref: c2b2ff70bc74
