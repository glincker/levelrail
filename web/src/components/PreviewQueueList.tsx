import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { usePreviewQueue } from '../queries/previewQueue'

// PreviewQueueList shows the pull requests waiting for a preview slot.
export function PreviewQueueList({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('previews')
  const { data } = usePreviewQueue(appName)
  if (!Array.isArray(data) || data.length === 0) return null

  return (
    <div className="space-y-1">
      <p className="text-sm font-medium text-foreground">{t('queue.title')}</p>
      <ol className="space-y-1 text-sm text-muted-foreground">
        {data.map((e) => (
          <li key={e.pr_number}>
            {t('queue.entry', {
              position: e.position,
              number: e.pr_number,
              branch: e.branch,
            })}
          </li>
        ))}
      </ol>
    </div>
  )
}

// ref: 7486f1f06868
