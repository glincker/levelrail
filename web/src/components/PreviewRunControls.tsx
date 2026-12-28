import {
  PauseGlassIcon,
  PlayGlassIcon,
  RefreshCwGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { toast } from '@/components/ui/toast'
import { PreviewResetData } from './PreviewResetData'
import {
  usePreviewRunAction,
  type PreviewRunAction,
} from '../queries/previewRunControls'

// PreviewRunControls redeploys one preview and toggles it between stopped and
// running without tearing down its database or domain.
export function PreviewRunControls({
  appName,
  prNumber,
  stopped,
  resetTarget,
}: {
  appName: string
  prNumber: number
  stopped: boolean
  // The preview app name, set when the preview has its own database.
  resetTarget?: string
}) {
  const t = useUntypedNamespaceT('previews')
  const run = usePreviewRunAction(appName)

  function fire(action: PreviewRunAction) {
    run.mutate(
      { prNumber, action },
      {
        onSuccess: () => {
          toast.add({
            title: t(`run.${action}Success`, { number: prNumber }),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({
            title: t('run.error'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  const toggle: PreviewRunAction = stopped ? 'wake' : 'stop'

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={run.isPending}
        aria-label={t('run.redeployLabel', { number: prNumber })}
        onClick={() => {
          fire('redeploy')
        }}
      >
        <RefreshCwGlassIcon size="1.4em" />
        {t('run.redeploy')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={run.isPending}
        aria-label={t(`run.${toggle}Label`, { number: prNumber })}
        onClick={() => {
          fire(toggle)
        }}
      >
        {stopped ? (
          <PlayGlassIcon size="1.4em" />
        ) : (
          <PauseGlassIcon size="1.4em" />
        )}
        {t(`run.${toggle}`)}
      </Button>
      {resetTarget ? (
        <PreviewResetData
          appName={appName}
          prNumber={prNumber}
          previewApp={resetTarget}
        />
      ) : null}
    </>
  )
}

// ref: ba4eb6126232
