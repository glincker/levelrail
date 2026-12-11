import { useTranslation } from 'react-i18next'
import { formatBytes } from '../../lib/format'
import { useVolumeUsage } from '../../queries/volumeUsage'

// Size, growth and days until full of every app volume, on any node.
export function VolumeUsageList() {
  const { t } = useTranslation('storage')
  const { data } = useVolumeUsage()
  if (!Array.isArray(data) || data.length === 0) return null

  return (
    <section
      aria-labelledby="volume-usage-title"
      className="rounded-lg border border-border px-4 py-3"
    >
      <h2 id="volume-usage-title" className="text-sm font-medium">
        {t('volumeUsage.title')}
      </h2>
      <ul className="mt-2 divide-y divide-border">
        {data.map((v) => (
          <li
            key={`${v.app}/${v.volume}`}
            className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-2 text-sm"
          >
            <span className="min-w-0 truncate font-medium">
              {v.app}/{v.volume}
            </span>
            <span className="flex flex-wrap items-center gap-x-4 text-muted-foreground tabular-nums">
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
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: 0eb00536a1a9
