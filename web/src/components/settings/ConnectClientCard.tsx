import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { CommandBlock } from '@/components/ui/code-block'
import { useBrand } from '../../hooks/useBrand'
import { useConnectInfo } from '../../queries/connectInfo'

const BrandQr = lazy(() => import('../security/BrandQr'))

/** ConnectClientCard shows what to compare when connecting another computer. It carries no credential. */
export function ConnectClientCard() {
  const { t } = useTranslation('settings')
  const brand = useBrand()
  const { data, error } = useConnectInfo()
  if (error) {
    return <p className="px-4 py-3 text-sm text-destructive">{error.message}</p>
  }
  if (!data) return null
  const cert = data.certificate
  return (
    <div className="space-y-3 px-4 py-3">
      {data.url_configured ? null : (
        <Alert>
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {t('cliAccessPage.connect.unset')}
          </AlertDescription>
        </Alert>
      )}
      <div className="flex flex-col gap-4 sm:flex-row sm:items-start">
        <dl className="grid min-w-0 flex-1 gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
          <dt className="text-muted-foreground">
            {t('cliAccessPage.connect.address')}
          </dt>
          <dd className="font-mono text-xs break-all">{data.url}</dd>
          <dt className="text-muted-foreground">
            {t('cliAccessPage.server.fingerprint')}
          </dt>
          <dd className="font-mono text-xs break-all">{data.fingerprint}</dd>
          <dt className="text-muted-foreground">
            {t('cliAccessPage.connect.certificate')}
          </dt>
          <dd>
            <Badge variant={cert.state === 'public' ? 'muted' : 'warning'}>
              {t(`cliAccessPage.connect.state.${cert.state}`)}
            </Badge>
          </dd>
          {cert.fingerprint_sha256 ? (
            <>
              <dt className="text-muted-foreground">
                {t('cliAccessPage.connect.certFingerprint')}
              </dt>
              <dd className="font-mono text-xs break-all">
                {cert.fingerprint_sha256}
              </dd>
            </>
          ) : null}
        </dl>
        <Suspense fallback={null}>
          <div className="shrink-0 self-center rounded-2xl bg-white p-1 ring-1 ring-black/5">
            <BrandQr
              value={data.url}
              label={t('cliAccessPage.connect.qrLabel')}
              size={148}
              logoSvg={brand.LogoSVG}
            />
          </div>
        </Suspense>
      </div>
      <CommandBlock code={data.command} />
      <p className="text-xs text-muted-foreground">
        {t('cliAccessPage.connect.note')}
      </p>
    </div>
  )
}

// ref: c6822ccb3f01
