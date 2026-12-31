import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlugGlassIcon, RotateCwGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { BrandLogoBadge } from './BrandLogoBadge'
import { logoIdForIntegration } from '../lib/brandLogos'
import { DisconnectConnectionDialog } from './ConnectionCard'
import {
  useAppIntegrations,
  useDetachAppIntegration,
} from '../queries/appIntegrations'
import { useRestartApp } from '../queries/apps'
import type { AppIntegration } from '../types/appIntegrations'

// Third-party tool add-ons (PostHog, Sentry, etc), distinct from the
// bucket/log-drain/database attachment cards this same Integrations tab
// already hosts: those attach an external *resource*, this attaches a
// curated internal/integrations catalog entry as env-var injection only.
const AttachIntegrationDialog = lazy(() =>
  import('./AttachIntegrationDialog').then((m) => ({
    default: m.AttachIntegrationDialog,
  })),
)

// Integration env is read at container start, so a change does nothing until a restart.
function RestartNotice({
  appName,
  onDone,
}: {
  appName: string
  onDone: () => void
}) {
  const { t } = useTranslation('deploys')
  const restart = useRestartApp()
  return (
    <Alert role="status" className="mb-3">
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>{t('integrationsRestart.title', { name: appName })}</span>
        {restart.isError ? (
          <span className="text-destructive">
            {t('pendingChanges.failed')} {restart.error.message}
          </span>
        ) : null}
        <Button
          size="sm"
          variant="outline"
          disabled={restart.isPending}
          onClick={() => {
            restart.mutate(appName, { onSuccess: onDone })
          }}
        >
          <RotateCwGlassIcon className="size-5" aria-hidden="true" />
          {restart.isPending
            ? t('pendingChanges.applying')
            : t('pendingChanges.restart')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

export function AppIntegrationsCard({ appName }: { appName: string }) {
  const integrationsQuery = useAppIntegrations(appName)
  const detach = useDetachAppIntegration(appName)
  const [detachTarget, setDetachTarget] = useState<AppIntegration | null>(null)

  const [needsRestart, setNeedsRestart] = useState(false)
  const { t } = useTranslation('integrations')

  const attached = integrationsQuery.data ?? []

  function handleDetach() {
    if (!detachTarget) return
    detach.mutate(detachTarget.id, {
      onSuccess: () => {
        toast.add({
          title: t('appCard.detached'),
          description: t('appCard.detachedDescription', {
            name: detachTarget.name,
            app: appName,
          }),
          type: 'success',
        })
        setDetachTarget(null)
        setNeedsRestart(true)
      },
      onError: (error) => {
        toast.add({
          title: t('appCard.detachFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader className="flex-row flex-wrap items-center justify-between space-y-0">
        <CardTitle>{t('appCard.title')}</CardTitle>
        <Suspense
          fallback={
            <Button type="button" size="sm" disabled>
              <PlugGlassIcon className="size-5" aria-hidden="true" />
              {t('appCard.attach')}
            </Button>
          }
        >
          <AttachIntegrationDialog
            appName={appName}
            attachedKeys={attached.map((a) => a.integration_key)}
            onAttached={() => {
              setNeedsRestart(true)
            }}
          />
        </Suspense>
      </CardHeader>
      <CardContent>
        {needsRestart ? (
          <RestartNotice
            appName={appName}
            onDone={() => {
              setNeedsRestart(false)
            }}
          />
        ) : null}
        {integrationsQuery.isLoading ? (
          <div className="space-y-2">
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
        ) : attached.length === 0 ? (
          <EmptyState
            icon={<PlugGlassIcon className="size-6" />}
            title={t('appCard.emptyTitle')}
            description={t('appCard.emptyDescription')}
          />
        ) : (
          <ul className="divide-y divide-border">
            {attached.map((integration) => (
              <li
                key={integration.id}
                className="flex items-center justify-between gap-4 py-2.5 first:pt-0 last:pb-0"
              >
                <div className="flex items-center gap-2">
                  <BrandLogoBadge
                    logoId={logoIdForIntegration(integration.integration_key)}
                    className="size-6"
                    fallback={
                      <PlugGlassIcon
                        className="size-5 shrink-0 text-muted-foreground"
                        aria-hidden="true"
                      />
                    }
                  />
                  <span className="text-sm font-medium text-foreground">
                    {integration.name}
                  </span>
                </div>
                <DisconnectConnectionDialog
                  open={detachTarget?.id === integration.id}
                  onOpenChange={(next) => {
                    setDetachTarget(next ? integration : null)
                  }}
                  title={t('appCard.detachTitle')}
                  description={t('appCard.detachDescription', {
                    app: appName,
                    name: integration.name,
                  })}
                  pending={detach.isPending}
                  actionLabel={t('appCard.detach')}
                  pendingLabel={t('appCard.detaching')}
                  onConfirm={handleDetach}
                />
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}
