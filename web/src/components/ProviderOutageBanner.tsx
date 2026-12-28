import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { BrandIcon } from './BrandIcon'
import { useProviderStatus } from '../queries/providerStatus'

const NAMES = {
  github: 'GitHub',
  cloudflare: 'Cloudflare',
  digitalocean: 'DigitalOcean',
}

// Says when a connected provider announces a problem, so it is ruled out first.
export function ProviderOutageBanner() {
  const { t } = useTranslation('providerStatus')
  const { data } = useProviderStatus()
  const down = data?.providers.filter((p) => p.degraded) ?? []
  if (!down.length) return null
  return (
    <>
      {down.map((p) => (
        <Alert key={p.provider}>
          <AlertDescription className="flex flex-wrap items-center gap-2">
            <BrandIcon name={p.provider} className="size-4" />
            <span>
              {t('down', {
                name: NAMES[p.provider],
                detail: p.description,
              })}
            </span>
            <a
              className="underline"
              href={p.url}
              target="_blank"
              rel="noreferrer"
            >
              {t('open')}
            </a>
          </AlertDescription>
        </Alert>
      ))}
    </>
  )
}

// ref: 869d89534f24
