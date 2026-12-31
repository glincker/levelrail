import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useRenewDomainCertificate } from '@/queries/domainTlsCert'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

/** Asks again for a domain's first certificate. */
export function RetryCertAction({ feed }: FixActionProps) {
  const app = feed.params?.app
  return app ? <RetryCert app={app} domain={feed.subject} /> : null
}

interface RetryCertProps {
  app: string
  domain: string
  onSettled?: () => void
}

/** The retry button for one app domain, shown to root only. */
export function RetryCert(props: RetryCertProps) {
  const isRoot = useIsRoot()
  return isRoot ? <Retry {...props} /> : null
}

function Retry({ app, domain, onSettled }: RetryCertProps) {
  const { t } = useTranslation('statusFix')
  const renew = useRenewDomainCertificate(app, domain)
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={renew.isPending}
        onClick={() => {
          renew.mutate(undefined, {
            onSettled: () => {
              refresh()
              onSettled?.()
            },
          })
        }}
      >
        {renew.isPending ? t('retryCert.pending') : t('retryCert.button')}
      </Button>
      {renew.isSuccess ? (
        <p role="status" className="w-full text-xs text-muted-foreground">
          {t('retryCert.requested')}
        </p>
      ) : null}
      <ActionError error={renew.error} />
    </>
  )
}

// ref: 925d01d9186e
