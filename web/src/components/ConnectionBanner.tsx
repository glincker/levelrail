import { useTranslation } from 'react-i18next'
import { useSyncExternalStore } from 'react'
import { WifiOffGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
} from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  dismissConnectionBanner,
  getConnectionSnapshot,
  retryNow,
  subscribeConnection,
} from '../lib/connectionStore'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'

export function ConnectionBanner() {
  const state = useSyncExternalStore(
    subscribeConnection,
    getConnectionSnapshot,
    getConnectionSnapshot,
  )
  const { t } = useTranslation('chromeControls')

  if (!state.offline || state.dismissed) {
    return null
  }

  return (
    <Alert variant="destructive" className="rounded-none border-x-0 border-t-0">
      <WifiOffGlassIcon size="1.4em" />
      <AlertTitle>{t('connection.title')}</AlertTitle>
      <AlertDescription>
        <span role="status" aria-live="polite">
          {state.probing
            ? t('connection.checking')
            : t('connection.attempts', { attempt: state.attempt })}
        </span>
        <span className="mt-2 block">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={state.probing}
            onClick={() => {
              void retryNow()
            }}
          >
            {state.probing ? <LevelrailLoader size="row" decorative /> : null}
            {t('connection.retry')}
          </Button>
        </span>
      </AlertDescription>
      <AlertAction>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t('connection.dismiss')}
          title={t('connection.dismiss')}
          onClick={dismissConnectionBanner}
        >
          <XGlassIcon size="1.4em" />
        </Button>
      </AlertAction>
    </Alert>
  )
}
