import { WrenchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useRedeployApp } from '../../hooks/useRedeployApp'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useUpdateApp } from '../../queries/apps'

export interface PortFixProps {
  appName: string
  port: number
  image: string
  rerunOf: string
}

/** Saves the port the app really listens on, then redeploys the same image. */
export function PortFix({ appName, port, image, rerunOf }: PortFixProps) {
  const t = useUntypedNamespaceT('connectSetup')
  const update = useUpdateApp(appName)
  const retry = useRedeployApp(appName, image, { rerunOf })
  return (
    <Button
      type="button"
      size="sm"
      disabled={update.isPending || retry.isPending}
      onClick={() => {
        update.mutate(
          { name: appName, port },
          {
            onSuccess: retry.redeploy,
            onError: (error) => {
              toast.add({ title: error.message, type: 'error' })
            },
          },
        )
      }}
    >
      <WrenchGlassIcon size="1.4em" aria-hidden="true" />
      {t('deployNext.port.action', { port })}
    </Button>
  )
}

// ref: 5b55622d1736
