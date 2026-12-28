import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useApplyLockdown } from '../../queries/containerChanges'
import type {
  LockdownResult,
  LockdownSuggestion,
} from '../../types/containerChanges'
import { visiblePath } from './visiblePath'

function ApplyLockdown({
  name,
  data,
}: {
  name: string
  data: LockdownSuggestion
}) {
  const { t } = useTranslation('appContainers')
  const { can } = useAbilities()
  const apply = useApplyLockdown(name)
  const [open, setOpen] = useState(false)
  // The first reply holds what was replaced; the undo reply does not.
  const [previous, setPrevious] = useState<LockdownResult['previous']>()
  const [undone, setUndone] = useState(false)

  if (!can('write:sensitive')) return null
  if (data.truncated || data.blocked.length > 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('changes.lockdown.cannotApply')}
      </p>
    )
  }
  const list = (paths: string[]) => paths.map(visiblePath).join(', ')
  const consequences = [t('changes.lockdown.confirmBody')]
  if (data.tmpfs.length > 0) {
    consequences.push(
      t('changes.lockdown.confirmTmpfs', { paths: list(data.tmpfs) }),
    )
  }
  if (data.volumes.length > 0) {
    consequences.push(
      t('changes.lockdown.confirmVolumes', { paths: list(data.volumes) }),
    )
  }

  return (
    <div className="space-y-1.5">
      {previous ? (
        <Alert variant="info">
          <AlertDescription className="flex flex-wrap items-center gap-2">
            {t('changes.lockdown.applied')}
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={apply.isPending}
              onClick={() => {
                apply.mutate(
                  { undo: previous },
                  {
                    onSuccess: () => {
                      setPrevious(undefined)
                      setUndone(true)
                    },
                  },
                )
              }}
            >
              {t('changes.lockdown.undo')}
            </Button>
          </AlertDescription>
        </Alert>
      ) : (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            apply.reset()
            setUndone(false)
            setOpen(true)
          }}
        >
          {t('changes.lockdown.apply')}
        </Button>
      )}
      {undone ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('changes.lockdown.undone')}
        </p>
      ) : null}
      {previous && apply.error ? (
        <Alert variant="destructive">
          <AlertDescription>{apply.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('changes.lockdown.confirmTitle')}
        consequences={consequences}
        confirmLabel={t('changes.lockdown.confirmAction')}
        pendingLabel={t('changes.lockdown.applying')}
        pending={apply.isPending}
        error={apply.error?.message}
        focusCancel
        onConfirm={() => {
          apply.mutate(
            { tmpfs: data.tmpfs, volumes: data.volumes },
            {
              onSuccess: (r) => {
                setPrevious(r.previous)
                setOpen(false)
              },
            },
          )
        }}
      />
    </div>
  )
}

export function LockdownSection({
  name,
  data,
}: {
  name: string
  data: LockdownSuggestion
}) {
  const { t } = useTranslation('appContainers')
  if (!data.available) {
    return (
      <p className="text-xs text-muted-foreground">
        {data.reason === 'too_young'
          ? t('changes.lockdown.tooYoung', {
              minutes: Math.ceil(data.min_age_seconds / 60),
            })
          : t('changes.lockdown.ageUnknown')}
      </p>
    )
  }
  const groups = [
    { key: 'tmpfs', paths: data.tmpfs },
    { key: 'volumes', paths: data.volumes },
    { key: 'blocked', paths: data.blocked },
  ].filter((g) => g.paths.length > 0)
  return (
    <section
      aria-label={t('changes.lockdown.title')}
      className="space-y-1.5 border-t pt-2"
    >
      <h3 className="text-sm font-medium">{t('changes.lockdown.title')}</h3>
      <p className="text-xs text-muted-foreground">
        {t(groups.length ? 'changes.lockdown.body' : 'changes.lockdown.none')}
      </p>
      {groups.map((g) => (
        <div key={g.key} className="flex flex-wrap items-center gap-1.5">
          <Badge variant={g.key === 'blocked' ? 'warning' : 'muted'}>
            {t(`changes.lockdown.${g.key}`)}
          </Badge>
          {g.paths.map((p) => (
            <code key={p} className="break-all text-xs">
              {visiblePath(p)}
            </code>
          ))}
        </div>
      ))}
      {data.truncated ? (
        <Badge variant="warning">{t('changes.truncated')}</Badge>
      ) : null}
      <ApplyLockdown name={name} data={data} />
    </section>
  )
}

// ref: cfa509f141c5
