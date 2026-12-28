import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useRenewDomainCertificate } from '@/queries/domainTlsCert'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

/** Asks again for a domain's first certificate. */
export function RetryCertAction({ feed }: FixActionProps) {
  const isRoot = useIsRoot()
  const app = feed.params?.app
  if (!isRoot || !app) return null
  return <Retry app={app} domain={feed.subject} />
}

function Retry({ app, domain }: { app: string; domain: string }) {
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
          renew.mutate(undefined, { onSettled: refresh })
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
