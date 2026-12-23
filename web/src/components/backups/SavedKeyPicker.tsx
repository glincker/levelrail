import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { BrandTile } from '../BrandLogoBadge'
import type { CompatibleConnections } from '../../types/backupTarget'

/** SavedKeyPicker offers keys already stored here; the empty value means type a new one. */
export function SavedKeyPicker({
  data,
  brand,
  value,
  onChange,
  allowNew = true,
}: Readonly<{
  data: CompatibleConnections
  brand: string
  value: string
  onChange: (ref: string) => void
  /** Offer typing a new key next to the saved ones. */
  allowNew?: boolean
}>) {
  const { t } = useTranslation('backups')
  const group = useId()
  const selected = data.candidates.find((c) => c.ref === value)

  if (data.candidates.length === 0) {
    return data.deep_link ? (
      <a
        href={data.deep_link}
        target="_blank"
        rel="noreferrer"
        className="text-sm underline underline-offset-4"
      >
        {t('target.savedKey.createKey')}
      </a>
    ) : null
  }

  return (
    <fieldset className="space-y-2">
      <legend className="mb-2 text-sm font-medium">
        {t('target.savedKey.label')}
      </legend>
      <div className="flex flex-wrap gap-2">
        {[...data.candidates, ...(allowNew ? [null] : [])].map((c) => {
          const ref = c?.ref ?? ''
          return (
            <label
              key={ref}
              className={cn(
                'flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm has-focus-visible:ring-2 has-focus-visible:ring-ring',
                ref === value
                  ? 'border-state-accent bg-state-selected'
                  : 'border-border hover:bg-muted',
              )}
            >
              <input
                type="radio"
                name={group}
                className="sr-only"
                checked={ref === value}
                onChange={() => {
                  onChange(ref)
                }}
              />
              {c ? <BrandTile name={brand} label={c.label} size="xs" /> : null}
              <span className="font-medium">
                {c ? c.label : t('target.savedKey.newKey')}
              </span>
              {c && c.owner_label !== c.label ? (
                <span className="text-xs text-muted-foreground">
                  {c.owner_label}
                </span>
              ) : null}
            </label>
          )
        })}
      </div>
      {selected?.warnings.includes('full_account_key') ? (
        <p className="text-xs text-tone-warning">
          {t('target.savedKey.fullAccount')}
        </p>
      ) : null}
      {data.mode === 'backup_only' ? (
        <p className="text-xs text-muted-foreground">
          {t('target.savedKey.backupOnly')}
        </p>
      ) : null}
    </fieldset>
  )
}

// ref: 2dcc82a83915
