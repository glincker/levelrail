import { createContext, lazy, Suspense, useContext, useState } from 'react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import type { FixActionProps } from './shared'

const RotateWebhookSecretDialog = lazy(() =>
  import('@/components/RotateWebhookSecretDialog').then((m) => ({
    default: m.RotateWebhookSecretDialog,
  })),
)

const OpenDialog = createContext<((app: string) => void) | null>(null)

// Sits above the row list: a feed refetch can drop the row, and the new
// secret is shown only once.
export function WebhookSecretHost({
  children,
}: Readonly<{ children: ReactNode }>) {
  const [app, setApp] = useState<string | null>(null)
  return (
    <OpenDialog.Provider value={setApp}>
      {children}
      {app ? (
        <Suspense fallback={null}>
          <RotateWebhookSecretDialog
            key={app}
            appName={app}
            onClose={() => {
              setApp(null)
            }}
          />
        </Suspense>
      ) : null}
    </OpenDialog.Provider>
  )
}

export function RotateWebhookAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const open = useContext(OpenDialog)
  const app = feed.params?.app
  if (!useAbilities().can('write:sensitive') || !app || !open) return null
  return (
    <Button
      size="sm"
      aria-label={t('rotateWebhook.label', { name: app })}
      onClick={() => {
        open(app)
      }}
    >
      {t('rotateWebhook.button')}
    </Button>
  )
}

// ref: a4e0d5a0452f
