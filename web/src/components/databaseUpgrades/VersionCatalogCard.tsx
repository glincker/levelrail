import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Switch } from '@/components/ui/switch'
import { useAbilities } from '@/hooks/useAbilities'
import { ApiError } from '@/lib/apiError'
import { scrollIfHashed } from '@/lib/paletteFields'
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  useDatabaseCatalog,
  useRefreshDatabaseCatalog,
  useSetDatabaseCatalogRemote,
} from '../../queries/databaseCatalog'

const HIDDEN_STATUS = [403, 501]

export function VersionCatalogCard() {
  const { t } = useTranslation('databaseUpgrades')
  const { can } = useAbilities()
  const { data, error, refetch } = useDatabaseCatalog()
  const refresh = useRefreshDatabaseCatalog()
  const setRemote = useSetDatabaseCatalogRemote()
  if (error instanceof ApiError && HIDDEN_STATUS.includes(error.status))
    return null
  if (!data && !error) return null
  const failure =
    refresh.error?.message ?? setRemote.error?.message ?? data?.last_error
  return (
    <Card id="version-catalog" ref={scrollIfHashed}>
      <CardHeader>
        <CardTitle>{t('catalog.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {error ? (
          <div className="space-y-2">
            <p role="alert" className="text-destructive">
              {t('loadFailed', { error: error.message })}
            </p>
            <Button variant="outline" size="sm" onClick={() => void refetch()}>
              {t('catalog.retry')}
            </Button>
          </div>
        ) : null}
        {data ? (
          <>
            <p>
              {data.last_checked
                ? t('catalog.lastChecked', {
                    when: formatRelativeTime(data.last_checked),
                  })
                : t('catalog.neverChecked')}
            </p>
            {data.disabled_reason ? (
              <p className="text-muted-foreground">{data.disabled_reason}</p>
            ) : null}
            {can('root') ? (
              <label className="flex items-center gap-2">
                <Switch
                  checked={data.remote_enabled}
                  disabled={setRemote.isPending}
                  onCheckedChange={(on) => setRemote.mutate(on)}
                  aria-label={t('catalog.remote')}
                />
                <span>{t('catalog.remote')}</span>
              </label>
            ) : (
              <p>
                {data.remote_enabled
                  ? t('catalog.remoteOn')
                  : t('catalog.remoteOff')}
              </p>
            )}
            {can('write:sensitive') ? (
              <Button
                variant="outline"
                size="sm"
                disabled={refresh.isPending}
                onClick={() => refresh.mutate()}
              >
                {t('catalog.refresh')}
              </Button>
            ) : null}
          </>
        ) : null}
        {failure ? (
          <p role="alert" className="break-words text-destructive">
            {failure}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: c0d5f86358b4
