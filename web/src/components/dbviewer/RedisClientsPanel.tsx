import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useRedisClients } from '../../queries/redisClients'

const COLUMNS = ['addr', 'user', 'db', 'cmd', 'age', 'idle', 'flags'] as const

/** Connected clients, longest idle first. Names are never sent by the server. */
export default function RedisClientsPanel({
  databaseName,
}: Readonly<{ databaseName: string }>) {
  const { t } = useTranslation('redisExplorer')
  const clients = useRedisClients(databaseName)
  const rows = [...(clients.data?.clients ?? [])].sort(
    (a, b) => b.idle - a.idle,
  )

  return (
    <section className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-medium">
          {clients.data
            ? t('clients.titleCount', { count: rows.length })
            : t('clients.title')}
        </h2>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={clients.isFetching}
          onClick={() => {
            void clients.refetch()
          }}
        >
          {t('clients.refresh')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{t('clients.note')}</p>
      {clients.isLoading ? (
        <Skeleton className="h-24 w-full" />
      ) : clients.error ? (
        <p className="text-sm text-destructive" role="alert">
          {clients.error.message}
        </p>
      ) : rows.length === 0 ? (
        <p className="rounded-lg border border-border bg-muted/30 px-4 py-4 text-center text-sm text-muted-foreground">
          {t('clients.empty')}
        </p>
      ) : (
        <div className="max-h-96 overflow-auto rounded-lg border border-border">
          <table className="w-full text-left font-mono text-xs">
            <thead className="sticky top-0 bg-muted text-muted-foreground">
              <tr>
                {COLUMNS.map((c) => (
                  <th key={c} scope="col" className="px-2 py-1">
                    {t(`clients.col.${c}`)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-border/60">
              {rows.map((c) => (
                <tr key={c.id}>
                  <td className="px-2 py-1">{c.addr}</td>
                  <td className="px-2 py-1">{c.user}</td>
                  <td className="px-2 py-1">{c.db}</td>
                  <td className="px-2 py-1">{c.cmd}</td>
                  <td className="px-2 py-1 tabular-nums">
                    {t('clients.seconds', { value: c.age })}
                  </td>
                  <td className="px-2 py-1 tabular-nums">
                    {t('clients.seconds', { value: c.idle })}
                  </td>
                  <td className="px-2 py-1">{c.flags}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {clients.data?.truncated ? (
        <p className="text-xs text-muted-foreground">
          {t('clients.truncated')}
        </p>
      ) : null}
    </section>
  )
}
