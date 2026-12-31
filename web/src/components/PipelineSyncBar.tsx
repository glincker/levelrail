import { useTranslation } from 'react-i18next'
import { GitBranchGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  usePipelineSync,
  useRunPipelineSync,
  useSetPipelineRepoTruth,
} from '../queries/pipelines'
import type { PipelineSyncOutcome } from '../types/pipelines'
import type { BadgeVariant } from '../lib/pipelineStatus'
import { formatDateTime } from '@/lib/formatDate'

const OUTCOME_VARIANT: Record<PipelineSyncOutcome, BadgeVariant> = {
  created: 'success',
  updated: 'success',
  unchanged: 'muted',
  diverged: 'warning',
  invalid: 'destructive',
  refused: 'destructive',
}

// Where pipeline definitions come from: the repository's pipeline directory,
// synced on every push to the tracked branch or on demand here.
export function PipelineSyncBar({ appName }: { appName: string }) {
  const { t } = useTranslation('pipelines')
  const { data: status } = usePipelineSync(appName)
  const sync = useRunPipelineSync(appName)
  const setTruth = useSetPipelineRepoTruth(appName)
  if (!status) {
    return null
  }
  if (!status.connected) {
    return (
      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <GitBranchGlassIcon className="size-5" aria-hidden="true" />
        {t('syncBar.connect')}
      </p>
    )
  }
  return (
    <div className="space-y-2 rounded-lg border border-border bg-muted/30 p-3">
      <div className="flex flex-wrap items-center gap-3">
        <div className="flex min-w-48 flex-1 flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <GitBranchGlassIcon className="size-5" aria-hidden="true" />
          {status.last_sha ? (
            <Badge variant="outline" title={status.last_sha}>
              {t('syncBar.syncedFrom', { sha: status.last_sha.slice(0, 7) })}
            </Badge>
          ) : (
            <span>{t('syncBar.notSynced')}</span>
          )}
          {status.last_synced_at ? (
            <span>{formatDateTime(new Date(status.last_synced_at))}</span>
          ) : null}
        </div>
        <div className="flex items-center gap-2 text-xs text-foreground">
          <Switch
            checked={status.repo_is_truth}
            disabled={setTruth.isPending}
            aria-label={t('syncBar.truth')}
            onCheckedChange={(next) =>
              setTruth.mutate(next, {
                onError: (e) => toast.add({ title: e.message, type: 'error' }),
              })
            }
          />{' '}
          {t('syncBar.truth')}{' '}
        </div>
        <Button
          variant="outline"
          size="sm"
          disabled={sync.isPending}
          onClick={() =>
            sync.mutate(undefined, {
              onError: (e) => toast.add({ title: e.message, type: 'error' }),
            })
          }
        >
          <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
          {sync.isPending ? t('syncBar.syncing') : t('syncBar.syncNow')}
        </Button>
      </div>
      {status.last_error ? (
        <p className="text-xs text-destructive">{status.last_error}</p>
      ) : null}
      {sync.data ? (
        <ul className="space-y-1 text-xs" aria-label={t('syncBar.result')}>
          {sync.data.items.length === 0 ? (
            <li className="text-muted-foreground">{t('syncBar.noFiles')}</li>
          ) : (
            sync.data.items.map((it) => (
              <li key={it.file} className="flex flex-wrap items-center gap-2">
                <Badge variant={OUTCOME_VARIANT[it.outcome]}>
                  {it.outcome}
                </Badge>
                <span className="font-medium text-foreground">{it.file}</span>
                {it.message ? (
                  <span className="text-muted-foreground">{it.message}</span>
                ) : null}
              </li>
            ))
          )}
        </ul>
      ) : null}
    </div>
  )
}
