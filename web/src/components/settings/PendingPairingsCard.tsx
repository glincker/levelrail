import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import { formatTime } from '@/lib/formatDate'
import { routeErrorMessage } from '../../lib/apiError'
import { usePairings, useRevokePairing } from '../../queries/pairings'

export function PendingPairingsCard() {
  const { t } = useTranslation('settings')
  const { data } = usePairings()
  const revoke = useRevokePairing()
  if (!data || data.length === 0) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('pendingPairings.title')}</CardTitle>
        <CardDescription>{t('pendingPairings.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="space-y-2">
          {data.map((p) => (
            <li
              key={`${p.kind}:${p.id}`}
              className="flex flex-wrap items-center justify-between gap-2 text-sm"
            >
              <span className="flex flex-wrap items-center gap-2">
                <Badge variant="muted">
                  {t(`pendingPairings.kind.${p.kind}`)}
                </Badge>
                <span className="font-mono text-xs">{p.id}</span>
                <span className="text-muted-foreground">
                  {t('pendingPairings.expires', {
                    when: formatTime(new Date(p.expires_at)),
                  })}
                </span>
              </span>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={revoke.isPending}
                onClick={() =>
                  revoke.mutate(p, {
                    onSuccess: () =>
                      toast.add({
                        title: t('pendingPairings.revoked'),
                        type: 'success',
                      }),
                    onError: (err) =>
                      toast.add({
                        title: routeErrorMessage(err),
                        type: 'error',
                      }),
                  })
                }
              >
                {t('pendingPairings.revoke')}
              </Button>
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: c83f1b277ac0
