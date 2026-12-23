import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useSetAppLoadBalancer,
  useUpstreamProbe,
} from '../queries/appLoadBalancer'

/** UpstreamHttpsNotice offers the HTTPS upstream when the app's own port speaks TLS. */
export function UpstreamHttpsNotice({ appName }: { appName: string }) {
  const { t } = useTranslation('https')
  const { data } = useUpstreamProbe(appName)
  const save = useSetAppLoadBalancer(appName)
  const [skip, setSkip] = useState(false)
  const probe = data?.upstream_probe
  if (!probe?.speaks_https || data?.config?.upstream_tls) return null

  const connect = () =>
    save.mutate(
      {
        ...data?.config,
        upstream_tls: skip
          ? { insecure_skip_verify: true }
          : { server_name: probe.server_name },
      },
      {
        onSuccess: () =>
          toast.add({ title: t('upstreamHttps.saved'), type: 'success' }),
        onError: (err) =>
          toast.add({
            title: t('upstreamHttps.saveFailed'),
            description: err instanceof Error ? err.message : '',
            type: 'error',
          }),
      },
    )

  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      <AlertDescription>
        <p className="font-medium">{t('upstreamHttps.title')}</p>
        <p className="text-xs">
          {probe.cert_trusted
            ? t('upstreamHttps.trusted', { name: probe.server_name })
            : t('upstreamHttps.untrusted', { name: probe.server_name })}
        </p>
        <fieldset className="mt-2 space-y-1 text-xs">
          <legend className="sr-only">{t('upstreamHttps.legend')}</legend>
          {[false, true].map((value) => (
            <label key={String(value)} className="flex items-center gap-2">
              <input
                type="radio"
                name={`upstream-verify-${appName}`}
                checked={skip === value}
                onChange={() => setSkip(value)}
              />
              {value ? t('upstreamHttps.skip') : t('upstreamHttps.verify')}
            </label>
          ))}
        </fieldset>
        <Button
          size="sm"
          className="mt-2"
          disabled={save.isPending}
          onClick={connect}
        >
          {t('upstreamHttps.connect')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}
