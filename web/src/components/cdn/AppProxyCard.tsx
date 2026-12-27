import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Switch } from '@/components/ui/switch'
import { useCanWriteSensitive } from '../../hooks/useCanWriteSensitive'
import { useAppCdn, useResyncAppCdn, useSetAppCdn } from '../../queries/appCdn'

/** AppProxyCard turns Cloudflare proxying on or off for one app's new DNS records. */
export function AppProxyCard({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('cdn')
  const { data } = useAppCdn(app)
  const save = useSetAppCdn(app)
  const resync = useResyncAppCdn(app)
  const allowed = useCanWriteSensitive()
  if (!data) return null
  const records = resync.data?.records ?? []
  const fixable =
    resync.data?.dry_run === true &&
    records.some((r) => r.result === 'would_update')
  // An old check no longer describes the records once the setting changes.
  const change = (proxied: boolean | null) => {
    resync.reset()
    save.mutate(proxied)
  }
  const following = data.proxied === null
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-3">
        <CardTitle>{t('proxy.title')}</CardTitle>
        <Switch
          aria-label={t('proxy.title')}
          checked={data.effective}
          disabled={save.isPending}
          onCheckedChange={change}
        />
      </CardHeader>
      <CardContent className="space-y-2 text-sm text-muted-foreground">
        <p>{t('proxy.body')}</p>
        <p>
          {following
            ? t('proxy.following', {
                state: data.global_proxied ? t('proxy.on') : t('proxy.off'),
              })
            : t('proxy.override')}
        </p>
        {following ? null : (
          <Button
            size="sm"
            variant="outline"
            writeAction
            disabled={save.isPending}
            onClick={() => change(null)}
          >
            {t('proxy.reset')}
          </Button>
        )}
        {save.isError ? (
          <p className="text-tone-danger">{save.error.message}</p>
        ) : null}
        {allowed ? (
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="outline"
              writeAction
              disabled={resync.isPending || save.isPending}
              onClick={() => resync.mutate(true)}
            >
              {t('proxy.check')}
            </Button>
            {fixable ? (
              <Button
                size="sm"
                writeAction
                disabled={resync.isPending || save.isPending}
                onClick={() => resync.mutate(false)}
              >
                {t('proxy.fix')}
              </Button>
            ) : null}
          </div>
        ) : null}
        {resync.isError ? (
          <p role="alert" className="text-tone-danger">
            {resync.error.message}
          </p>
        ) : null}
        {resync.data ? (
          records.length === 0 ? (
            <p role="status">{t('proxy.noRecords')}</p>
          ) : (
            <ul role="status" className="space-y-1">
              {records.map((r) => (
                <li key={`${r.domain} ${r.name} ${r.type}`}>
                  <span className="font-mono text-xs break-all text-foreground">
                    {r.domain} ({r.type})
                  </span>{' '}
                  <span
                    className={
                      r.result === 'error' ? 'text-tone-danger' : undefined
                    }
                  >
                    {t(`proxy.result.${r.result}`)}
                  </span>
                  {r.message ? (
                    <span className="block">{r.message}</span>
                  ) : null}
                </li>
              ))}
            </ul>
          )
        ) : null}
      </CardContent>
    </Card>
  )
}
