import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { cn } from '@/lib/utils'
import { useAbilities } from '../../hooks/useAbilities'
import type { MarketplaceJob } from '../../queries/pluginMarketplace'
import { useCleanPluginOrphans, usePlugins } from '../../queries/plugins'

export function InstallJobProgress({
  job,
  readError,
  fromVersion,
}: Readonly<{
  job: (MarketplaceJob & { undo_failed?: boolean }) | undefined
  readError: string
  fromVersion: string
}>) {
  const { t } = useTranslation('pluginUpdates')
  const bad = job?.state === 'failed' || job?.state === 'rolled_back'
  const step = job?.steps.find((s) => s.state === 'failed')?.name
  let outcome = ''
  if (job?.undo_failed) {
    outcome = t('progress.undoFailed')
  } else if (bad && fromVersion) {
    outcome =
      job?.state === 'rolled_back'
        ? t('progress.restored', { version: fromVersion })
        : t('progress.unchanged')
  } else if (bad) {
    outcome = t('progress.undone')
  }
  return (
    <div className="space-y-3">
      <ol aria-label={t('progress.label')} className="space-y-1">
        {(job?.steps ?? []).map((s) => (
          <li key={s.name} className="flex justify-between gap-2 text-sm">
            <span>{t(`progress.steps.${s.name}`)}</span>
            <span
              className={cn(
                'text-muted-foreground',
                s.state === 'failed' && 'text-destructive',
              )}
            >
              {t(`progress.states.${s.state}`)}
            </span>
          </li>
        ))}
      </ol>
      <p aria-live="polite" className="text-sm text-muted-foreground">
        {bad || job?.state === 'ready' ? '' : t('progress.background')}
      </p>
      {bad ? (
        <Alert variant="destructive">
          <AlertTitle>
            {step
              ? t('progress.failed', { step: t(`progress.steps.${step}`) })
              : t('progress.failedPlain')}
          </AlertTitle>
          <AlertDescription className="space-y-1">
            <p className="break-words">{job?.error}</p>
            <p>{outcome}</p>
            {step && !job?.undo_failed ? (
              <p>{t(`progress.next.${step}`)}</p>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}
      {job && job.state === 'failed' && !fromVersion ? (
        <RemoveLeftovers name={job.plugin_id} />
      ) : null}
      {readError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('progress.lost', { message: readError })}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

// Only when no installed record exists; the server refuses otherwise.
function RemoveLeftovers({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('pluginUpdates')
  const { can } = useAbilities()
  const { data: installed } = usePlugins()
  const clean = useCleanPluginOrphans()
  const [open, setOpen] = useState(false)
  if (!can('root') || !installed || installed.some((p) => p.name === name)) {
    return null
  }
  if (clean.data) {
    const removed = clean.data.removed ?? []
    return (
      <p role="status" className="text-sm break-words text-muted-foreground">
        {removed.length > 0
          ? t('leftovers.removed', { items: removed.join(', ') })
          : t('leftovers.none')}
      </p>
    )
  }
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => setOpen(true)}
      >
        {t('leftovers.action')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        tone="destructive"
        title={t('leftovers.action')}
        description={t('leftovers.confirm', { name })}
        confirmLabel={t('leftovers.action')}
        pending={clean.isPending}
        error={clean.error?.message}
        onConfirm={() => clean.mutate(name)}
      />
    </>
  )
}

// ref: 6498ee87291e
