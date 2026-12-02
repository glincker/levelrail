import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { formatAge } from '../lib/format'
import { useLocalBackupStatus } from '../queries/backupTargets'

function Item({
  label,
  tone,
  children,
}: {
  label: string
  tone: string
  children: ReactNode
}) {
  return (
    <div className={`min-w-0 rounded-lg px-3 py-2 ${tone}`}>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm break-words text-foreground">{children}</dd>
    </div>
  )
}

// Local disk outcome of this process, so a skipped backup for low disk is
// visible without reading logs. Hidden when the call fails.
export function LocalBackupStatusStrip() {
  const { t } = useTranslation('settings')
  const { data: st } = useLocalBackupStatus()
  if (!st) return null
  return (
    <section aria-label={t('localBackupStatus.title')}>
      <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
        <Item label={t('localBackupStatus.lastOk')} tone="bg-tone-success-soft">
          {st.last_ok_at
            ? formatAge(st.last_ok_at)
            : t('localBackupStatus.never')}
        </Item>
        <Item
          label={t('localBackupStatus.lastSkip')}
          tone="bg-tone-warning-soft"
        >
          {st.last_skip ? (
            <>
              <span className="font-medium">
                {t('localBackupStatus.lowDisk')}
              </span>{' '}
              {formatAge(st.last_skip_at)}
              <span className="block text-xs text-muted-foreground">
                {st.last_skip}
              </span>
            </>
          ) : (
            t('localBackupStatus.none')
          )}
        </Item>
        <Item label={t('localBackupStatus.keep')} tone="bg-tone-info-soft">
          {st.keep > 0
            ? t('localBackupStatus.keepValue', { count: st.keep })
            : t('localBackupStatus.none')}
        </Item>
        <Item label={t('localBackupStatus.floor')} tone="bg-tone-info-soft">
          {st.min_free_mb > 0
            ? t('localBackupStatus.floorValue', { mb: st.min_free_mb })
            : t('localBackupStatus.none')}
        </Item>
      </dl>
    </section>
  )
}
