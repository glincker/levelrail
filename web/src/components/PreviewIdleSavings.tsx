import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatBytes } from '../lib/format'
import { usePreviewIdleReport } from '../queries/previewIdle'

// PreviewIdleSavings says how many previews sleep now and what that saves.
export function PreviewIdleSavings({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('previews')
  const { data } = usePreviewIdleReport(appName)
  if (!data || !data.previews?.length) return null

  return (
    <p className="text-sm text-muted-foreground" role="status">
      {t('idleSavings.asleep', {
        asleep: data.asleep,
        total: data.previews.length,
      })}
      {data.freed_bytes > 0
        ? ` ${t('idleSavings.freed', { size: formatBytes(data.freed_bytes) })}`
        : ''}
      {data.memory_gib_hours_7d
        ? ` ${t('idleSavings.week', { hours: data.memory_gib_hours_7d.toFixed(1) })}`
        : ''}
    </p>
  )
}

// ref: 410ddfce7e68
