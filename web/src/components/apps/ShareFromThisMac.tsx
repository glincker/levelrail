import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { isDesktopShell } from '../../lib/sessionLinkHash'
import { loginOptionsQueryOptions } from '../../queries/signIn'
import { Button } from '../ui/button'

const SHAREABLE_NAME = /^[a-z0-9-]+$/

/** ShareFromThisMac only sets a fragment; the desktop app watches it and asks for confirmation. */
export function ShareFromThisMac({ appName }: { appName: string }) {
  const { t } = useTranslation('common')
  const eligible = isDesktopShell() && SHAREABLE_NAME.test(appName)
  // No request in a plain browser: the app overview has a request budget.
  const { data } = useQuery({
    ...loginOptionsQueryOptions(),
    enabled: eligible,
  })
  if (!eligible || data?.local_vm !== true) return null

  return (
    <div className="flex justify-end">
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          // Clear first so a repeat click is a new change the app can see.
          window.history.replaceState(
            null,
            '',
            window.location.pathname + window.location.search,
          )
          window.location.hash = `lr-desktop-share=${appName}`
        }}
      >
        {t('shareFromThisMac')}
      </Button>
    </div>
  )
}

// ref: 1a4a90f0c76f
