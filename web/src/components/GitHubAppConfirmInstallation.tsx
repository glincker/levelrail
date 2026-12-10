import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import {
  useConnectGitHubAppInstallation,
  useGitHubAppInstallationPreview,
} from '../queries/githubApp'

// The account name comes from the server's lookup, never from the URL: a
// crafted link must not choose what the operator is asked to approve.
export function GitHubAppConfirmInstallation({
  installationID,
  onDone,
}: Readonly<{ installationID: number; onDone: () => void }>) {
  const { t } = useTranslation('settings')
  const preview = useGitHubAppInstallationPreview(installationID)
  const connect = useConnectGitHubAppInstallation()

  const dismiss = (
    <Button type="button" variant="outline" size="sm" onClick={onDone}>
      {t('githubConnect.confirm.dismiss')}
    </Button>
  )

  if (preview.isPending) {
    return <Skeleton className="h-16 w-full" />
  }
  if (preview.isError) {
    return (
      <Banner
        variant="warning"
        title={preview.error.message}
        action={dismiss}
      />
    )
  }

  const account = preview.data.account_login
  return (
    <Banner
      variant="warning"
      title={t('githubConnect.confirm.title', { account })}
      action={
        <div className="flex gap-2">
          {dismiss}
          <Button
            type="button"
            size="sm"
            disabled={connect.isPending}
            onClick={() => {
              connect.mutate(installationID, {
                onSuccess: () => {
                  toast.add({
                    title: t('githubConnect.confirm.connected', { account }),
                    type: 'success',
                  })
                  onDone()
                },
                onError: (err) => {
                  toast.add({ title: err.message, type: 'error' })
                },
              })
            }}
          >
            {t('githubConnect.confirm.connect')}
          </Button>
        </div>
      }
    >
      {t('githubConnect.confirm.body')}
    </Banner>
  )
}

// ref: 3e026a28678a
