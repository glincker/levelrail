import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  PlugGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useProbeRegistryCredential } from '../../queries/registryVendors'

// Checks typed values against the registry without storing them, so a bad
// password is caught before it is saved or replaces a working one.
export function ProbeCredentialButton({
  host,
  username,
  password,
}: Readonly<{ host: string; username: string; password: string }>) {
  const { t } = useTranslation('settings')
  const probe = useProbeRegistryCredential()
  const input = {
    registry_host: host.trim(),
    username: username.trim(),
    password,
  }
  const ready =
    input.registry_host !== '' && input.username !== '' && password !== ''
  // An answer about values that were edited since is not shown.
  const current =
    probe.variables?.registry_host === input.registry_host &&
    probe.variables.username === input.username &&
    probe.variables.password === password
  const result = current ? probe.data : undefined
  const failed = result ? !result.ok : current && probe.isError
  const message = current
    ? (result?.message ?? probe.error?.message)
    : undefined

  return (
    <div className="space-y-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={!ready || probe.isPending}
        onClick={() => {
          probe.mutate(input)
        }}
      >
        <PlugGlassIcon className="size-5" aria-hidden="true" />
        {probe.isPending
          ? t('registryVendors.testing')
          : t('registryVendors.test')}
      </Button>
      {message ? (
        <Alert variant={failed ? 'destructive' : 'default'}>
          {failed ? (
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
          ) : (
            <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
          )}
          <AlertDescription>{message}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

// ref: 21df6acff9a5
