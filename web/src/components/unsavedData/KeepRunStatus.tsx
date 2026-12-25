import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import type { KeepRun } from '../../queries/unsavedData'

const STEPS = ['stop', 'copy', 'save', 'wait'] as const

/** What this one copy is doing, or how it ended. */
export function KeepRunStatus({ app, run }: { app: string; run: KeepRun }) {
  const { t } = useTranslation('unsavedData')
  if (run.state === 'running') {
    const at = STEPS.findIndex((s) => s === run.step)
    return (
      <div role="status" className="space-y-1 text-sm">
        <p className="font-medium">
          {t(`step.${run.step}`, { defaultValue: t('step.hold') })}
        </p>
        {at >= 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('step.of', { at: at + 1, total: STEPS.length })}
          </p>
        ) : null}
      </div>
    )
  }
  const kept = run.state === 'done' || run.state === 'kept_not_ready'
  const calm = run.state === 'done' || run.state === 'given_up'
  const volume = run.folders?.[0]?.volume
  return (
    <Alert variant={calm ? 'default' : 'destructive'}>
      <AlertDescription>
        <p className="font-medium">{t(`ended.${run.state}`)}</p>
        {kept && run.folders?.length ? (
          <ul className="text-xs">
            {run.folders.map((f) => (
              <li key={f.path} className="break-all">
                {t('ended.where', { path: f.path, volume: f.volume })}
              </li>
            ))}
          </ul>
        ) : null}
        {run.state !== 'done' && run.message ? (
          <p className="break-words text-xs">{run.message}</p>
        ) : null}
        {kept && volume ? (
          <Link
            to="/apps/$name/volumes"
            params={{ name: app }}
            search={{ volume }}
            hash="volume-backups"
            className="font-medium underline underline-offset-4"
          >
            {t('ended.backup')}
          </Link>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}

// ref: 7472fe46cc26
