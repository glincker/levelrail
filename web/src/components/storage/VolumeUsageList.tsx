import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { FillBar, type Tone } from '@/components/kit'
import { TONE } from '@/components/kit/tone'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatBytes } from '../../lib/format'
import { useVolumeUsage, type VolumeUsage } from '../../queries/volumeUsage'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { LoadError } from '@/components/LoadError'
import { isHiddenLoadError } from '../../lib/apiError'

// The server sends the live alert limit; without it no level is claimed.
type LevelKey =
  'volumeUsage.isFull' | 'volumeUsage.overAlert' | 'volumeUsage.withinAlert'

function level(v: VolumeUsage): { tone: Tone; key: LevelKey | null } {
  if (v.percent === undefined || v.status !== 'ok') {
    return { tone: 'neutral', key: null }
  }
  if (v.percent >= 100) return { tone: 'danger', key: 'volumeUsage.isFull' }
  if (!v.alert_percent) return { tone: 'info', key: null }
  return v.percent >= v.alert_percent
    ? { tone: 'warning', key: 'volumeUsage.overAlert' }
    : { tone: 'success', key: 'volumeUsage.withinAlert' }
}

function VolumeRow({ v }: { v: VolumeUsage }) {
  const { t } = useTranslation('storage')
  const name = `${v.app}/${v.volume}`
  const { tone, key } = level(v)
  const actions = [
    {
      hash: 'volume-backups',
      label: t('volumeUsage.backups'),
      aria: t('volumeUsage.backupsLabel', { name }),
    },
    {
      hash: 'volume-grow',
      label: t('volumeUsage.grow'),
      aria: t('volumeUsage.growLabel', { name }),
    },
    {
      hash: 'volume-files',
      label: t('volumeUsage.clean'),
      aria: t('volumeUsage.cleanLabel', { name }),
    },
  ]
  return (
    <li className="space-y-1 py-2 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
        <TruncatedText
          as="span"
          text={name}
          className="min-w-0 truncate font-medium"
        />
        <span className="flex gap-1">
          {actions.map((a) => (
            <Link
              key={a.hash}
              to="/apps/$name/volumes"
              params={{ name: v.app }}
              search={{ volume: v.volume }}
              hash={a.hash}
              aria-label={a.aria}
              className={buttonVariants({ variant: 'ghost', size: 'xs' })}
            >
              {a.label}
            </Link>
          ))}
        </span>
      </div>
      {v.percent !== undefined && v.status !== 'unmeasured' ? (
        <FillBar
          value={v.percent}
          tone={tone}
          label={t('volumeUsage.barLabel', { name })}
        />
      ) : null}
      <p className="flex flex-wrap gap-x-4 text-muted-foreground tabular-nums">
        {key ? <span className={TONE[tone].text}>{t(key)}</span> : null}
        {v.status === 'unmeasured' ? (
          <span>{t('volumeUsage.unmeasured')}</span>
        ) : (
          <>
            {v.used_bytes !== undefined ? (
              <span>{formatBytes(v.used_bytes)}</span>
            ) : null}
            {v.percent !== undefined ? (
              <span>
                {t(
                  v.budget_bytes
                    ? 'volumeUsage.ofBudget'
                    : 'volumeUsage.ofDisk',
                  { percent: Math.round(v.percent) },
                )}
              </span>
            ) : null}
            {v.growth_bytes_per_day && v.growth_bytes_per_day > 0 ? (
              <span>
                {t('volumeUsage.growth', {
                  size: formatBytes(v.growth_bytes_per_day),
                })}
              </span>
            ) : null}
            {v.days_until_full !== undefined ? (
              <span>
                {t('volumeUsage.full', {
                  count: Math.round(v.days_until_full),
                })}
              </span>
            ) : null}
            {v.status === 'stale' ? (
              <span>{t('volumeUsage.stale')}</span>
            ) : null}
          </>
        )}
      </p>
    </li>
  )
}

const SORTS = ['fullest', 'largest', 'name'] as const
type VolumeSort = (typeof SORTS)[number]

const volumeName = (v: VolumeUsage) => `${v.app}/${v.volume}`

// Unmeasured volumes carry no numbers, so they sort last.
function compare(sort: VolumeSort) {
  return (a: VolumeUsage, b: VolumeUsage) => {
    if (sort === 'fullest') return (b.percent ?? -1) - (a.percent ?? -1)
    if (sort === 'largest') {
      return (b.used_bytes ?? -1) - (a.used_bytes ?? -1)
    }
    return volumeName(a).localeCompare(volumeName(b))
  }
}

// Size, growth and days until full of every app volume, on any node.
export function VolumeUsageList() {
  const { t } = useTranslation('storage')
  const { data, error, refetch } = useVolumeUsage()
  const [query, setQuery] = useState('')
  const [sort, setSort] = useState<VolumeSort>('fullest')
  if (!data && error && !isHiddenLoadError(error)) {
    return (
      <LoadError
        title={t('volumeUsage.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (!Array.isArray(data) || data.length === 0) return null
  const needle = query.trim().toLowerCase()
  const shown = data
    .filter((v) => volumeName(v).toLowerCase().includes(needle))
    .sort(compare(sort))

  return (
    <section
      aria-labelledby="volume-usage-title"
      className="rounded-lg border border-border px-4 py-3"
    >
      <h2 id="volume-usage-title" className="text-sm font-medium">
        {t('volumeUsage.title')}
      </h2>
      {data.length > 1 ? (
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <Input
            type="search"
            className="max-w-xs"
            aria-label={t('volumeUsage.filter')}
            placeholder={t('volumeUsage.filter')}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          <div
            role="group"
            aria-label={t('volumeUsage.sortLabel')}
            className="inline-flex rounded-md border p-0.5"
          >
            {SORTS.map((s) => (
              <Button
                key={s}
                type="button"
                size="xs"
                variant={sort === s ? 'secondary' : 'ghost'}
                aria-pressed={sort === s}
                onClick={() => setSort(s)}
              >
                {t(`volumeUsage.sort.${s}`)}
              </Button>
            ))}
          </div>
        </div>
      ) : null}
      {shown.length === 0 ? (
        <p role="status" className="mt-2 text-sm text-muted-foreground">
          {t('volumeUsage.noMatch')}
        </p>
      ) : null}
      <ul className="mt-2 divide-y divide-border">
        {shown.map((v) => (
          <VolumeRow key={`${v.app}/${v.volume}`} v={v} />
        ))}
      </ul>
    </section>
  )
}

// ref: 0eb00536a1a9
