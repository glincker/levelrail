import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { formatDateTime } from '@/lib/formatDate'
import { useNodeMaintenance } from '../../queries/nodeMaintenance'
import { serverSectionId } from './serverSections'

/** NodeMaintenanceNotice tells the server page about the open or next window without scrolling to the card. */
export function NodeMaintenanceNotice({
  nodeId,
}: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('nodeMaintenance')
  const list = useNodeMaintenance(nodeId)
  const windows = list.data ?? []
  const active = windows.find((w) => w.state === 'active')
  const next = windows
    .filter((w) => w.state === 'pending')
    .sort((a, b) => Date.parse(a.starts_at) - Date.parse(b.starts_at))[0]
  const shown = active ?? next
  if (!shown) return null

  return (
    <div className="flex flex-wrap items-center gap-2 text-sm">
      <Badge variant={active ? 'warning' : 'muted'}>{t('badge')}</Badge>
      <span>
        {active
          ? t('notice.active', {
              time: formatDateTime(new Date(shown.ends_at)),
            })
          : t('notice.next', {
              time: formatDateTime(new Date(shown.starts_at)),
            })}
      </span>
      {shown.reason ? (
        <span className="text-muted-foreground">{shown.reason}</span>
      ) : null}
      <a
        href={`#${serverSectionId('maintenance')}`}
        className="text-xs text-muted-foreground underline hover:text-foreground"
      >
        {t('notice.view')}
      </a>
    </div>
  )
}

// ref: df0c0add6a21
