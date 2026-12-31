import { Controller, type Control, type FieldErrors } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { DurationInput } from '@/components/ui/duration-input'
import type { BackupResourceKind } from '../types/alerts'
import type { AppVolume } from '../types/appDetail'
import type { DatabaseResource } from '../types/databaseDetail'

const BACKUP_RESOURCE_KIND_OPTIONS: {
  value: BackupResourceKind
  labelKey: string
}[] = [
  { value: 'database', labelKey: 'database' },
  { value: 'volume', labelKey: 'appVolume' },
]

export interface BackupMissingFormShape {
  backupResourceKind: BackupResourceKind | ''
  backupDatabaseName: string
  backupVolumeName: string
  forDuration: string
}

interface BackupMissingFieldsProps {
  idPrefix: string
  control: Control<BackupMissingFormShape>
  errors: FieldErrors<BackupMissingFormShape>
  backupResourceKind: string
  databases: DatabaseResource[]
  volumes: AppVolume[] | undefined
}

// Shared by CreateAlertRuleDialog and EditAlertRuleDialog: the
// backup_missing-kind fields (watch target, database/volume picker,
// grace period) render identically in both, differing only in the
// `idPrefix` used for element ids/labels. Callers cast their own,
// larger form's control/errors down to BackupMissingFormShape since
// that shape is a strict subset of both dialogs' full schemas.
export function BackupMissingFields({
  idPrefix,
  control,
  errors,
  backupResourceKind,
  databases,
  volumes,
}: BackupMissingFieldsProps) {
  const { t } = useTranslation('backups')
  return (
    <>
      <Field>
        <FieldLabel htmlFor={`${idPrefix}-backup-resource-kind`}>
          {t('missingFields.watches')}
        </FieldLabel>
        <Controller
          control={control}
          name="backupResourceKind"
          render={({ field }) => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger
                id={`${idPrefix}-backup-resource-kind`}
                className="w-full"
              >
                <SelectValue placeholder={t('missingFields.chooseKind')} />
              </SelectTrigger>
              <SelectContent>
                {BACKUP_RESOURCE_KIND_OPTIONS.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {t(`missingFields.${option.labelKey}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        />
        <FieldError errors={[errors.backupResourceKind]} />
      </Field>

      {backupResourceKind === 'database' ? (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-backup-database`}>
            {t('missingFields.database')}
          </FieldLabel>
          {databases.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('missingFields.noDatabases')}
            </p>
          ) : (
            <Controller
              control={control}
              name="backupDatabaseName"
              render={({ field }) => (
                <Select value={field.value} onValueChange={field.onChange}>
                  <SelectTrigger
                    id={`${idPrefix}-backup-database`}
                    className="w-full"
                  >
                    <SelectValue
                      placeholder={t('missingFields.chooseDatabase')}
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {databases.map((db) => (
                      <SelectItem key={db.name} value={db.name}>
                        {db.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            />
          )}
          <FieldError errors={[errors.backupDatabaseName]} />
        </Field>
      ) : backupResourceKind === 'volume' ? (
        <Field>
          <FieldLabel htmlFor={`${idPrefix}-backup-volume`}>
            {t('missingFields.volume')}
          </FieldLabel>
          {!volumes || volumes.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('missingFields.noVolumes')}
            </p>
          ) : (
            <Controller
              control={control}
              name="backupVolumeName"
              render={({ field }) => (
                <Select value={field.value} onValueChange={field.onChange}>
                  <SelectTrigger
                    id={`${idPrefix}-backup-volume`}
                    className="w-full"
                  >
                    <SelectValue
                      placeholder={t('missingFields.chooseVolume')}
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {volumes.map((v) => (
                      <SelectItem key={v.name} value={v.name}>
                        {v.name} ({v.container_path})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            />
          )}
          <FieldError errors={[errors.backupVolumeName]} />
        </Field>
      ) : null}

      <Field>
        <FieldLabel htmlFor={`${idPrefix}-backup-missing-for-duration`}>
          {t('missingFields.grace')}
        </FieldLabel>
        <Controller
          control={control}
          name="forDuration"
          render={({ field }) => (
            <DurationInput
              id={`${idPrefix}-backup-missing-for-duration`}
              value={field.value}
              onChange={field.onChange}
              onBlur={field.onBlur}
            />
          )}
        />
        <FieldDescription>{t('missingFields.graceHint')}</FieldDescription>
        <FieldError errors={[errors.forDuration]} />
      </Field>
    </>
  )
}
