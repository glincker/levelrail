import { useTranslation } from 'react-i18next'
import { useEffect } from 'react'
import { ListChecksGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { usePreflightApp, usePreflightNewApp } from '../queries/preflight'
import type { PreflightRequest } from '../types/preflight'
import { PreflightReportList } from './PreflightReportList'
import type { RegistryLogin } from '../lib/registryLogin'

type RunnerState = ReturnType<typeof usePreflightApp>

function PreflightBody({
  run,
  label,
  pending,
  error,
  report,
  onAddStorage,
  mountedPaths,
  login,
  onAddLogin,
}: {
  login?: RegistryLogin | null
  onAddLogin?: (host: string) => void
  onAddStorage?: (path: string) => void
  mountedPaths?: string[]
  run: () => void
  label: string
  pending: boolean
  error: Error | null
  report: RunnerState['data']
}) {
  const { t } = useTranslation('panelCopy')
  return (
    <div className="space-y-3">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={pending}
        onClick={run}
      >
        <ListChecksGlassIcon size="1.4em" aria-hidden="true" />
        {pending ? t('preflight.checking') : label}
      </Button>
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
      {report ? (
        <PreflightReportList
          report={report}
          onAddStorage={onAddStorage}
          mountedPaths={mountedPaths}
          login={login}
          onAddLogin={onAddLogin}
        />
      ) : null}
    </div>
  )
}

// "Run preflight" for an existing app: read-only checks of its stored config.
export function AppPreflightCard({ appName }: { appName: string }) {
  const { t } = useTranslation('panelCopy')
  const preflight = usePreflightApp(appName)
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ListChecksGlassIcon className="size-5" aria-hidden="true" />
          {t('preflight.title')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <PreflightBody
          run={() => preflight.mutate({})}
          label={t('preflight.run')}
          pending={preflight.isPending}
          error={preflight.error}
          report={preflight.data}
        />
      </CardContent>
    </Card>
  )
}

// Mounted in the create flow: checks the app being described before it exists.
export function NewAppPreflight({
  request,
  onAddStorage,
  login,
  onAddLogin,
}: {
  request: PreflightRequest
  onAddStorage?: (path: string) => void
  login?: RegistryLogin | null
  onAddLogin?: (host: string) => void
}) {
  const { t } = useTranslation('panelCopy')
  const preflight = usePreflightNewApp()
  const loginName = login?.name
  useEffect(() => {
    if (loginName) preflight.mutate(request)
    // Re-runs once per added login, not on every form edit.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loginName])
  return (
    <PreflightBody
      run={() => preflight.mutate(request)}
      label={t('preflight.beforeCreate')}
      pending={preflight.isPending}
      error={preflight.error}
      report={preflight.data}
      onAddStorage={onAddStorage}
      mountedPaths={request.volume_paths}
      login={login}
      onAddLogin={onAddLogin}
    />
  )
}
