import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { imageRegistryHost } from '../../lib/registryHost'
import { appDetailQueryOptions, useUpdateApp } from '../../queries/apps'
import { CreateRegistryCredentialDialog } from '../CreateRegistryCredentialDialog'
import { RedeployOffer } from './RedeployOffer'

// Adds a login for the image's registry and sets it on the app in one step.
export function RegistryLoginFix({
  appName,
  image,
  offerRedeploy = false,
}: {
  appName: string
  image: string
  offerRedeploy?: boolean
}) {
  const { can } = useAbilities()
  const host = imageRegistryHost(image)
  if (!host || !can('write') || !can('write:sensitive')) return null
  return (
    <AddLogin appName={appName} host={host} offerRedeploy={offerRedeploy} />
  )
}

function AddLogin({
  appName,
  host,
  offerRedeploy,
}: {
  appName: string
  host: string
  offerRedeploy: boolean
}) {
  const { t } = useTranslation('fixit')
  const updateApp = useUpdateApp(appName, { inlineError: true })
  const queryClient = useQueryClient()
  const { data: app } = useQuery(appDetailQueryOptions(appName))
  // The login the open dialog says it replaces, null while it is closed.
  const [shown, setShown] = useState<string | null>(null)
  const [attaching, setAttaching] = useState(false)
  const [added, setAdded] = useState(false)

  // Another tab may have set a login while the dialog was open: keep that one.
  const attach = async (name: string, replaces: string) => {
    setAttaching(true)
    try {
      const now = await queryClient.fetchQuery({
        ...appDetailQueryOptions(appName),
        staleTime: 0,
      })
      if ((now.registry_credential ?? '') !== replaces) {
        toast.add({ title: t('actions.loginChanged', { name }), type: 'error' })
        return
      }
      await updateApp.mutateAsync({ name: appName, registry_credential: name })
      setAdded(true)
      toast.add({ title: t('actions.loginSet', { name }), type: 'success' })
    } catch (error) {
      const reason = error instanceof Error ? error.message : String(error)
      toast.add({
        title: t('actions.loginNotSet', { name, error: reason }),
        type: 'error',
      })
    } finally {
      setAttaching(false)
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={!app || attaching}
        onClick={() => setShown(app?.registry_credential ?? '')}
      >
        <KeyGlassIcon size="1.4em" aria-hidden="true" />
        {t('actions.addLogin')}
      </Button>
      {offerRedeploy && added ? <RedeployOffer appName={appName} /> : null}
      {shown !== null ? (
        <CreateRegistryCredentialDialog
          initialHost={host}
          note={
            shown ? t('actions.loginReplaces', { current: shown }) : undefined
          }
          onDismiss={() => setShown(null)}
          onCreated={({ name }) => void attach(name, shown)}
        />
      ) : null}
    </div>
  )
}

// ref: 1c481d8e78e8
