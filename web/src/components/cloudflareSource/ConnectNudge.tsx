import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { usePersistedFlag } from '../../hooks/usePersistedFlag'
import { NUDGE_STORAGE_KEY } from '../../lib/cloudflareSource'
import { useCloudflareConnected } from '../../hooks/useCloudflareSource'

// One quiet line on the DNS page until the user dismisses it or connects.
export function ConnectNudge() {
  const { t } = useTranslation('accessSetup')
  const connected = useCloudflareConnected()
  const [dismissed, setDismissed] = usePersistedFlag(NUDGE_STORAGE_KEY)
  if (connected || dismissed) return null
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <span>{t('cloudflareSource.nudge')}</span>
      <Button
        size="xs"
        variant="outline"
        render={<Link to="/hubs/cloudflare" />}
        nativeButton={false}
      >
        {t('cloudflareSource.connect')}
      </Button>
      <Button
        size="xs"
        variant="ghost"
        onClick={() => {
          setDismissed(true)
        }}
      >
        {t('cloudflareSource.dismiss')}
      </Button>
    </div>
  )
}
