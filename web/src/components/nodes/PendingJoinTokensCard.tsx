import { ConfirmAction } from '@/components/ui/confirm-action'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import { LoadError } from '@/components/LoadError'
import { isHiddenLoadError, routeErrorMessage } from '../../lib/apiError'
import {
  usePendingJoinTokens,
  useRevokeJoinTokens,
} from '../../queries/nodeJoinTokens'
import { formatTime } from '@/lib/formatDate'

export function PendingJoinTokensCard() {
  const { t } = useTranslation('nodes')
  const { data, error, refetch } = usePendingJoinTokens()
  const revoke = useRevokeJoinTokens()
  if (!data && error && !isHiddenLoadError(error)) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (!data || data.length === 0) return null

  const run = (id?: string, done?: () => void) =>
    revoke.mutate(id, {
      onSuccess: (res) => {
        toast.add({
          title: t('joinTokens.revoked', { count: res.revoked }),
          type: 'success',
        })
        done?.()
      },
      onError: (err) =>
        toast.add({ title: routeErrorMessage(err), type: 'error' }),
    })

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('joinTokens.title', { count: data.length })}</CardTitle>
        <CardDescription>{t('joinTokens.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        <ul className="space-y-2">
          {data.map((tok) => (
            <li
              key={tok.id}
              className="flex flex-wrap items-center justify-between gap-2 text-sm"
            >
              <span>
                <span className="font-mono text-xs">{tok.id}</span>{' '}
                <span className="text-muted-foreground">
                  {t('joinTokens.expires', {
                    when: formatTime(new Date(tok.expires_at)),
                  })}
                </span>
              </span>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={revoke.isPending}
                onClick={() => run(tok.id)}
              >
                {t('joinTokens.revoke')}
              </Button>
            </li>
          ))}
        </ul>
        {data.length > 1 ? (
          <ConfirmAction
            trigger={(open) => (
              <Button
                type="button"
                size="sm"
                variant="destructive"
                disabled={revoke.isPending}
                onClick={open}
              >
                {t('joinTokens.revokeAll')}
              </Button>
            )}
            title={t('joinTokens.revokeAllTitle', { count: data.length })}
            consequences={[t('joinTokens.revokeAllConsequence')]}
            confirmLabel={t('joinTokens.revokeAll')}
            pending={revoke.isPending}
            onConfirm={(close) => run(undefined, close)}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}
