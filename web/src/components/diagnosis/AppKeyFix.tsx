import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { ApiError } from '../../lib/apiError'
import { generateAppKey, isAppKeyName, type AppKeyName } from '../../lib/appKey'
import { fetchApp } from '../../queries/apps'
import { fetchSecretKeys, secretKeys, setSecret } from '../../queries/secrets'
import type { DiagnosisFix } from '../../types/diagnosis'
import { RedeployOffer } from './RedeployOffer'

export function AppKeyFix({
  appName,
  fixes,
}: {
  appName: string
  fixes: DiagnosisFix[]
}) {
  const { can } = useAbilities()
  const name = fixes
    .flatMap((f) => f.changes)
    .map((c) => c.field.replace(/^env\./, ''))
    .find(isAppKeyName)
  if (!name || !can('write:sensitive')) return null
  return <GenerateKey appName={appName} name={name} />
}

function GenerateKey({ appName, name }: { appName: string; name: AppKeyName }) {
  const { t } = useTranslation('fixit')
  const queryClient = useQueryClient()
  // The value lives only inside this call: it is never state, a mutation variable or a result.
  const save = useMutation({
    mutationFn: async (): Promise<'saved' | 'exists'> => {
      const [keys, app] = await Promise.all([
        fetchSecretKeys(appName),
        fetchApp(appName),
      ])
      if (
        keys.some((k) => k.key === name) ||
        app.env?.[name] !== undefined ||
        app.vault_env?.[name] !== undefined ||
        app.database_env?.[name] !== undefined ||
        app.database_attachment?.env_var === name
      ) {
        return 'exists'
      }
      try {
        await setSecret(appName, {
          key: name,
          value: generateAppKey(name),
          onlyIfAbsent: true,
        })
      } catch (error) {
        // Another tab or person saved one since the read above.
        if (
          error instanceof ApiError &&
          error.status === 409 &&
          error.code === 'secret_exists'
        ) {
          return 'exists'
        }
        throw error
      }
      return 'saved'
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: secretKeys.list(appName) })
    },
    onError: (error) => toast.add({ title: error.message, type: 'error' }),
  })

  if (save.data) {
    return (
      <div className="flex flex-wrap items-center gap-2">
        <p role="status" className="text-xs text-muted-foreground">
          {t(save.data === 'saved' ? 'actions.keySaved' : 'actions.keyExists', {
            name,
          })}
        </p>
        <RedeployOffer appName={appName} />
      </div>
    )
  }
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={save.isPending}
      onClick={() => save.mutate()}
    >
      <KeyGlassIcon size="1.4em" aria-hidden="true" />
      {t('actions.generateKey', { name })}
    </Button>
  )
}

// ref: 1e32478d2803
