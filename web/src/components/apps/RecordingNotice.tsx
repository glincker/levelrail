import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'

/** Shown while the server is recording the open terminal session. */
export function RecordingNotice() {
  const { t } = useTranslation('terminalRecording')
  return (
    <div
      role="status"
      className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground"
    >
      <Badge variant="destructive">{t('badge')}</Badge>
      <span>{t('notice')}</span>
    </div>
  )
}
