import { LoadError } from '@/components/LoadError'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { BrandTile } from '@/components/BrandLogoBadge'
import { useQueryClient } from '@tanstack/react-query'
import { useDisconnectGitConnection } from '../queries/gitConnections'
import {
  refreshGitHubAccounts,
  useGitHubConnectPoll,
  useGitHubConnectStatus,
  useStartGitHubConnect,
} from '../queries/githubConnect'

// Sign in to the shared GitHub App with a one-time code; nothing renders
// until the operator sets its client ID.
export function GitHubQuickConnect() {
  const { t } = useTranslation('settings')
  const status = useGitHubConnectStatus()
  const start = useStartGitHubConnect()
  const poll = useGitHubConnectPoll(start.data)
  const disconnect = useDisconnectGitConnection()
  const queryClient = useQueryClient()

  const data = status.data
  if (status.isError && !data) {
    return (
      <LoadError error={status.error} onRetry={() => void status.refetch()} />
    )
  }
  if (!data || (!data.available && data.connections.length === 0)) return null

  const result = poll.data?.status
  const waiting =
    start.data && !poll.isError && (!result || result === 'pending')

  return (
    <div className="space-y-3 rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center gap-3">
        <BrandTile
          name="github"
          label={t('gitConnectionsHub.hosts.github.name')}
          size="md"
        />
        <div className="min-w-0 flex-1">
          <p className="text-sm font-medium text-foreground">
            {t('githubConnect.quick.title')}
          </p>
          <p className="text-xs text-muted-foreground">
            {t('githubConnect.quick.body')}
          </p>
        </div>
        {data.install_url ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            render={
              <a href={data.install_url} target="_blank" rel="noreferrer" />
            }
          >
            {t('githubConnect.quick.repos')}
          </Button>
        ) : null}
        {data.available && !waiting ? (
          <Button
            type="button"
            size="sm"
            disabled={start.isPending}
            onClick={() => {
              start.mutate()
            }}
          >
            {t('githubConnect.quick.signIn')}
          </Button>
        ) : null}
      </div>

      {waiting ? (
        <div className="flex flex-wrap items-end gap-3">
          <CodeBlock
            code={start.data.user_code}
            title={t('githubConnect.quick.code')}
            wrapToggle={false}
            className="min-w-48"
          />
          <Button
            type="button"
            size="sm"
            render={
              <a
                href={start.data.verification_uri}
                target="_blank"
                rel="noreferrer"
              />
            }
          >
            {t('githubConnect.quick.enter')}
          </Button>
          <p className="text-xs text-muted-foreground" role="status">
            {t('githubConnect.quick.waiting')}
          </p>
        </div>
      ) : null}

      {start.error || poll.error ? (
        <Banner
          variant="critical"
          title={(start.error ?? poll.error)?.message}
        />
      ) : null}
      {result === 'expired' || result === 'denied' ? (
        <Banner variant="warning" title={t(`githubConnect.quick.${result}`)} />
      ) : null}

      {data.connections.map((c) => (
        <div key={c.id} className="flex flex-wrap items-center gap-2 text-sm">
          <span className="font-medium text-foreground">
            {c.account_name || c.label}
          </span>
          {c.connection.status !== 'ok' && data.available ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={start.isPending || Boolean(waiting)}
              onClick={() => {
                start.mutate()
              }}
            >
              {t('githubConnect.quick.signInAgain')}
            </Button>
          ) : (
            <Badge
              variant={c.connection.status === 'ok' ? 'success' : 'warning'}
            >
              {c.connection.status === 'ok'
                ? t('githubConnect.quick.connected')
                : t('githubConnect.quick.signInAgain')}
            </Badge>
          )}
          <div className="ml-auto">
            <ConfirmAction
              title={t('githubConnect.quick.disconnectTitle', {
                account: c.account_name || c.label,
              })}
              consequences={[t('githubConnect.quick.disconnectEffect')]}
              confirmLabel={t('githubConnect.quick.disconnect')}
              pending={disconnect.isPending}
              error={disconnect.error?.message}
              onConfirm={(close) => {
                disconnect.mutate(c.id, {
                  onSuccess: () => {
                    refreshGitHubAccounts(queryClient)
                    close()
                  },
                })
              }}
              trigger={(open) => (
                <Button type="button" variant="ghost" size="sm" onClick={open}>
                  {t('githubConnect.quick.disconnect')}
                </Button>
              )}
            />
          </div>
        </div>
      ))}
    </div>
  )
}

// ref: ce3b76936fd1
