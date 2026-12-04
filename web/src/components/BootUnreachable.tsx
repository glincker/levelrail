import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from './ui/button'

// Shown when the server gives no answer at start, instead of guessing signed in or out.
export function BootUnreachable({ onRetry }: { onRetry: () => Promise<void> }) {
  const { t } = useTranslation('common')
  const [retrying, setRetrying] = useState(false)
  return (
    <main className="flex min-h-svh items-center justify-center bg-background p-4 text-foreground">
      <div role="alert" className="max-w-sm space-y-3 text-center">
        <h1 className="text-lg font-semibold">{t('boot.unreachableTitle')}</h1>
        <p className="text-sm text-muted-foreground">
          {t('boot.unreachableBody')}
        </p>
        <Button
          autoFocus
          disabled={retrying}
          onClick={() => {
            setRetrying(true)
            void onRetry().finally(() => {
              setRetrying(false)
            })
          }}
        >
          {retrying ? t('boot.retrying') : t('boot.retry')}
        </Button>
      </div>
    </main>
  )
}

// ref: 5fba064e7d5b
