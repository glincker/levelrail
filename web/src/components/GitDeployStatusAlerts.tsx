import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'

// CreateAppFromGitFields' own progress/error alerts for its three-step
// submit sequence (create app, connect git source, trigger build). Split
// out once the parent form crossed a comfortable single-file size, the
// same reasoning GitBuildSourceFields' own doc comment gives for its
// split. Takes plain booleans/strings rather than the mutation objects
// themselves, so this stays a pure presentational component independent
// of which mutation library backs the parent's submit flow.
export function GitDeployStatusAlerts({
  connectingSource,
  triggeringBuild,
  createAppError,
  connectSourceError,
  buildError,
}: {
  connectingSource: boolean
  triggeringBuild: boolean
  createAppError?: string
  connectSourceError?: string
  buildError?: string
}) {
  const { t } = useTranslation('alertUi')
  return (
    <>
      {connectingSource ? (
        <Alert>
          <AlertDescription>{t('gitDeploy.connecting')}</AlertDescription>
        </Alert>
      ) : null}

      {triggeringBuild ? (
        <Alert>
          <AlertDescription>{t('gitDeploy.triggering')}</AlertDescription>
        </Alert>
      ) : null}

      {createAppError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{createAppError}</AlertDescription>
        </Alert>
      ) : null}

      {connectSourceError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {t('gitDeploy.connectFailed', { error: connectSourceError })}
          </AlertDescription>
        </Alert>
      ) : null}

      {buildError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {t('gitDeploy.buildFailed', { error: buildError })}
          </AlertDescription>
        </Alert>
      ) : null}
    </>
  )
}
