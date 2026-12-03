import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { formatAbsolute } from '../../lib/dateFormat'
import { useIpCaRoot } from '../../queries/ipCaRoot'

const FILE_NAME = 'server-ip-root-ca.crt'

function download(pem: string) {
  const url = URL.createObjectURL(
    new Blob([pem], { type: 'application/x-pem-file' }),
  )
  const link = document.createElement('a')
  link.href = url
  link.download = FILE_NAME
  link.click()
  URL.revokeObjectURL(url)
}

export function IpCaRootSection({ isRoot }: { isRoot: boolean }) {
  const { t } = useTranslation('ipAccess')
  const [asked, setAsked] = useState(false)
  const { data, error, isFetching, refetch } = useIpCaRoot(asked)

  return (
    <div className="space-y-2 border-t border-border pt-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium text-foreground">
          {t('caRoot.title')}
        </h3>
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!isRoot || isFetching}
            onClick={() => {
              if (asked) void refetch()
              else setAsked(true)
            }}
          >
            {isFetching ? t('caRoot.loading') : t('caRoot.show')}
          </Button>
          {data && !error ? (
            <Button
              type="button"
              size="sm"
              onClick={() => {
                download(data.certificate)
              }}
            >
              <DownloadGlassIcon size="1.4em" aria-hidden="true" />
              {t('caRoot.download')}
            </Button>
          ) : null}
        </div>
      </div>
      <p className="text-xs text-muted-foreground">{t('caRoot.trust')}</p>
      <p className="text-xs text-muted-foreground">{t('caRoot.scope')}</p>
      {isRoot ? null : (
        <p className="text-xs text-muted-foreground">{t('rootOnly')}</p>
      )}
      {error ? (
        <p role="status" className="text-sm text-muted-foreground">
          {error.status === 404
            ? t('caRoot.none')
            : t('caRoot.failed', { message: error.message })}
        </p>
      ) : null}
      {data && !error ? (
        <div className="space-y-1.5">
          <p className="text-xs text-muted-foreground">
            {t('caRoot.details', {
              subject: data.subject,
              date: formatAbsolute(data.not_after),
            })}
          </p>
          <p className="text-xs font-medium text-muted-foreground">
            {t('caRoot.fingerprint')}
          </p>
          <CommandBlock
            code={data.sha256_fingerprint}
            label={t('caRoot.fingerprint')}
            prompt={false}
            wrap
          />
        </div>
      ) : null}
    </div>
  )
}

// ref: 182ea1f64f51
