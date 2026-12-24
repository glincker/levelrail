import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { FieldError, FieldHint, FieldSectionLabel } from '@/components/ui/field'
import {
  storageRowError,
  volumeNameFromPath,
  type StorageRow,
} from '../lib/createAppVolumes'

// Named volumes for an app that does not exist yet, sent with the create call.
export function CreateAppStorageFields({
  value,
  onChange,
  disabled,
}: {
  value: StorageRow[]
  onChange: (rows: StorageRow[]) => void
  disabled?: boolean
}) {
  const { t } = useTranslation('newApp')
  const id = useId()
  const update = (index: number, patch: Partial<StorageRow>) => {
    onChange(value.map((r, i) => (i === index ? { ...r, ...patch } : r)))
  }
  return (
    <div className="space-y-3">
      <FieldSectionLabel>{t('fields.storage')}</FieldSectionLabel>
      <FieldHint>{t('fields.storageHint')}</FieldHint>
      {value.map((row, i) => {
        const error = storageRowError(value, i)
        return (
          <div key={i} className="space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <Input
                id={`${id}-path-${String(i)}`}
                aria-label={t('fields.storagePath')}
                aria-invalid={error !== null}
                className="min-w-40 flex-[2] font-mono"
                placeholder="/data" // i18n-ignore
                disabled={disabled}
                value={row.path}
                onChange={(e) => {
                  update(i, { path: e.target.value })
                }}
              />
              <Input
                aria-label={t('fields.storageName')}
                className="min-w-28 flex-1 font-mono"
                placeholder={volumeNameFromPath(row.path)}
                disabled={disabled}
                value={row.name}
                onChange={(e) => {
                  update(i, { name: e.target.value })
                }}
              />
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={disabled}
                onClick={() => {
                  onChange(value.filter((_, j) => j !== i))
                }}
              >
                {t('fields.storageRemove')}
              </Button>
            </div>
            {error ? (
              <FieldError>{t(`fields.storageError.${error}`)}</FieldError>
            ) : null}
          </div>
        )
      })}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={disabled}
        onClick={() => {
          onChange([...value, { name: '', path: '' }])
        }}
      >
        {t('fields.storageAdd')}
      </Button>
    </div>
  )
}
