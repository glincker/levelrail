import { lazy, Suspense, useState } from 'react'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useCloudflareAccounts } from '@/queries/cloudflareAccounts'
import { useCloudflareZones } from '@/queries/cloudflareZones'
import type { AccountAction } from './AccountDialogs'

const AccountDialogs = lazy(() => import('./AccountDialogs'))

export function CloudflareAccounts({
  tokenUrl,
}: Readonly<{ tokenUrl?: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const accounts = useCloudflareAccounts(true).data?.accounts
  const [action, setAction] = useState<AccountAction | null>(null)
  // An empty stored list can mean "never listed". With one account the live
  // zone list is that account's, so it can answer instead.
  const sole = accounts?.length === 1 && accounts[0]?.zones.length === 0
  const live = useCloudflareZones(sole).data?.zones
  if (!accounts?.length) return null

  return (
    <section
      aria-label={t('accounts.title')}
      className="flex flex-wrap items-center gap-2"
    >
      <h2 className="text-sm font-medium">{t('accounts.title')}</h2>
      <ul className="contents">
        {accounts.map((account) => (
          <li
            key={account.id}
            className="flex flex-wrap items-center gap-1.5 rounded-lg border border-border py-1 pr-1 pl-2.5 text-sm"
          >
            <TruncatedText text={account.name} className="max-w-48" />
            {account.primary ? (
              <Badge variant="muted">{t('accounts.primary')}</Badge>
            ) : null}
            {account.check && !account.check.valid ? (
              <Badge variant="destructive">{t('invalid')}</Badge>
            ) : null}
            <span className="text-xs text-muted-foreground">
              {account.zones.length > 0 || (sole && live)
                ? t('accounts.zones', {
                    count: account.zones.length || (live?.length ?? 0),
                  })
                : t('accounts.zonesUnlisted')}
            </span>
            {(['rename', 'remove'] as const).map((kind) => (
              <Button
                key={kind}
                type="button"
                size="xs"
                variant="ghost"
                aria-label={t(`accounts.${kind}Named`, { name: account.name })}
                onClick={() => setAction({ kind, account })}
              >
                {t(`accounts.${kind}`)}
              </Button>
            ))}
          </li>
        ))}
      </ul>
      <Button
        type="button"
        size="xs"
        variant="outline"
        onClick={() => setAction({ kind: 'add' })}
      >
        {t('accounts.add')}
      </Button>
      {action ? (
        <Suspense fallback={null}>
          <AccountDialogs
            action={action}
            tokenUrl={tokenUrl}
            onClose={() => setAction(null)}
          />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: 0bf48514e671
