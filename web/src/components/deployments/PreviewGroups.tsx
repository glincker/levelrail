import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import {
  usePreviewGroups,
  useTeardownPreviewGroup,
  type PreviewGroup,
} from '../../queries/previewGroups'
import { LoadError } from '../LoadError'

/** Pull requests with previews in several apps, each removable at once. */
export function PreviewGroups() {
  const { t } = useTranslation('previews')
  const allowed = useCanDeploy()
  const query = usePreviewGroups()
  const teardown = useTeardownPreviewGroup()
  const [asking, setAsking] = useState<PreviewGroup | null>(null)
  if (query.isError && !query.data) {
    return (
      <LoadError
        title={t('groups.loadError')}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    )
  }
  const groups = (query.data ?? []).filter((g) => g.previews.length > 1)
  const failed = Object.entries(teardown.data?.failed ?? {})
  if (groups.length === 0 && failed.length === 0) return null
  const names = asking?.previews.map((p) => p.app_name) ?? []
  return (
    <section aria-label={t('groups.title')} className="space-y-2">
      <h2 className="text-sm font-medium">{t('groups.title')}</h2>
      {failed.length > 0 ? (
        <div role="alert" className="text-sm text-tone-danger">
          <p>{t('groups.failed')}</p>
          <ul>
            {failed.map(([app, message]) => (
              <li key={app} className="break-all">
                {t('groups.failedRow', { app, message })}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {teardown.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {teardown.error.message}
        </p>
      ) : null}
      <ul className="divide-y divide-border rounded-lg border border-border bg-card">
        {groups.map((g) => (
          <li
            key={`${g.repo}#${g.pr_number}`}
            className="flex flex-wrap items-center gap-x-4 gap-y-1 p-3 text-sm"
          >
            <span className="font-medium break-all">
              {t('groups.row', { repo: g.repo, number: g.pr_number })}
            </span>
            <span className="min-w-0 flex-1 text-xs break-all text-muted-foreground">
              {g.previews.map((p) => p.app_name).join(', ')}
            </span>
            {allowed ? (
              <Button
                size="sm"
                variant="outline"
                writeAction
                disabled={teardown.isPending}
                onClick={() => setAsking(g)}
              >
                {t('groups.removeAll')}
              </Button>
            ) : null}
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        title={t('groups.confirmTitle', { number: asking?.pr_number })}
        description={t('groups.confirmDescription')}
        consequences={names.map((app) => t('groups.consequence', { app }))}
        confirmLabel={t('groups.removeAll')}
        tone="destructive"
        onConfirm={() => {
          if (!asking) return
          teardown.mutate({ repo: asking.repo, pr_number: asking.pr_number })
          setAsking(null)
        }}
      />
    </section>
  )
}

// ref: 5c5854488825
