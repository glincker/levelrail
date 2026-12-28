import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { formatBytes } from '../../lib/format'
import type { BackupContent } from '../../types/backupHistory'

// The logical databases one backup holds, each one choosable for a restore.
export function BackupContents({
  contents,
  excluded,
  onToggle,
}: {
  contents: BackupContent[]
  excluded: ReadonlySet<string>
  onToggle: (database: string, include: boolean) => void
}) {
  const { t } = useTranslation('restorePreview')
  const baseId = useId()

  if (contents.length === 0) {
    return (
      <p className="text-xs text-muted-foreground">{t('contents.mainOnly')}</p>
    )
  }
  return (
    <fieldset className="space-y-2 rounded-md border border-border p-3">
      <legend className="px-1 text-sm font-medium">
        {t('contents.title')}
      </legend>
      <ul className="max-h-48 space-y-1.5 overflow-y-auto">
        {contents.map((c, index) => (
          <li key={c.database} className="flex items-center gap-2">
            <Checkbox
              id={`${baseId}-${index}`}
              checked={!excluded.has(c.database)}
              disabled={contents.length === 1}
              onCheckedChange={(next) => {
                onToggle(c.database, next === true)
              }}
            />
            <Label htmlFor={`${baseId}-${index}`} className="min-w-0 break-all">
              {c.database}
            </Label>
            <span className="ml-auto shrink-0 text-xs text-muted-foreground">
              {formatBytes(c.bytes)} ·{' '}
              {t('contents.logins', { value: c.logins })}
            </span>
          </li>
        ))}
      </ul>
      {contents.length > 1 ? (
        <p className="text-xs text-muted-foreground">{t('contents.hint')}</p>
      ) : null}
    </fieldset>
  )
}

// ref: 694238be9ce9
