import { formatTime } from '@/lib/formatDate'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TruncatedText } from '../components/ui/TruncatedText'
import { useWallboard, type WallboardItem } from '../queries/wallboard'

export const Route = createFileRoute('/wallboard')({
  component: WallboardPage,
})

const GOOD = ['ready', 'running', 'succeeded', 'asleep']
const BAD = ['failing', 'failed', 'unreachable', 'offline', 'critical']

function Group({
  title,
  items,
}: Readonly<{ title: string; items: WallboardItem[] }>) {
  return (
    <section className="space-y-2">
      <h2 className="text-xl font-medium">{title}</h2>
      <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
        {items.map((i) => (
          <li
            key={`${i.name}-${i.state}`}
            className={`rounded-lg border p-3 ${
              BAD.includes(i.state)
                ? 'text-tone-danger border-current'
                : 'border-border'
            }`}
          >
            <TruncatedText as="p" className="text-lg" text={i.name} />
            <p
              className={
                GOOD.includes(i.state)
                  ? 'text-sm text-muted-foreground'
                  : 'text-sm'
              }
            >
              {i.state}
            </p>
          </li>
        ))}
      </ul>
    </section>
  )
}

// The token lives in the URL fragment, which the browser never sends to the server.
function WallboardPage() {
  const { t } = useTranslation('wallboard')
  const token = window.location.hash.slice(1)
  const { data, isError } = useWallboard(token)
  if (!token || (isError && !data))
    return <p className="p-8 text-xl">{t('invalid')}</p>
  if (!data) return null
  return (
    <main className="min-h-dvh space-y-6 p-6">
      <p className="text-sm text-muted-foreground">
        {t('updated', {
          time: formatTime(data.generated_at),
        })}
        {isError ? ` ${t('stale')}` : ''}
      </p>
      {data.alerts?.length ? (
        <Group title={t('alerts')} items={data.alerts} />
      ) : null}
      <Group title={t('servers')} items={data.servers} />
      <Group title={t('apps')} items={data.apps} />
      <Group title={t('backups')} items={data.backups} />
    </main>
  )
}

// ref: 28d49fc880fb
