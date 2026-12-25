import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import { formatSize } from '@/lib/format'
import type { StorageMissing } from '../../queries/backupTargetStorage'

// A copy row carries the kind "copy", so the key decides which page owns the backup.
function backupsLink({ key, resource }: StorageMissing) {
  const params = { name: resource.split('/')[0] }
  if (key.startsWith('volumes/')) {
    return { to: '/apps/$name/volumes', params }
  }
  if (key.startsWith('compose/')) return { to: '/apps/$name', params }
  return { to: '/databases/$name', params }
}

export function MissingBackupsList({
  missing,
  truncated,
}: {
  missing: StorageMissing[]
  truncated: boolean
}) {
  const { t } = useTranslation('backupStorage')
  return (
    <section className="space-y-2 rounded-md border border-border p-3 text-sm">
      <h3 className="font-medium text-tone-warning">
        {t('missing.title', { count: missing.length })}
      </h3>
      <p className="text-muted-foreground">{t('missing.next')}</p>
      <ul className="max-h-48 divide-y divide-border overflow-y-auto">
        {missing.map((m) => (
          <li
            key={`${m.history_id}/${m.key}`}
            className="flex min-w-0 flex-col py-2"
          >
            <TruncatedText
              as={Link}
              text={m.resource}
              tagProps={backupsLink(m)}
              className="font-medium underline underline-offset-2"
            />
            <span className="text-muted-foreground">
              {formatDateTime(new Date(m.started_at))} · {formatSize(m.bytes)}
            </span>
          </li>
        ))}
      </ul>
      {truncated ? (
        <p className="text-muted-foreground">{t('missing.truncated')}</p>
      ) : null}
    </section>
  )
}

// ref: 03d8095a7058
