import { useTranslation } from 'react-i18next'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import type { DataExportAuth } from '../../types/dataExport'

export interface OpenSearchValues {
  index: string
  auth: DataExportAuth
  username: string
  apiKey: string
}

/** OpenSearchFields is the index and optional credential of a bulk API destination. */
export function OpenSearchFields({
  values,
  onChange,
}: Readonly<{
  values: OpenSearchValues
  onChange: (next: Partial<OpenSearchValues>) => void
}>) {
  const { t } = useTranslation('dataExport')
  return (
    <>
      <Field>
        <FieldLabel htmlFor="export-os-index">{t('form.osIndex')}</FieldLabel>
        <Input
          id="export-os-index"
          autoComplete="off"
          value={values.index}
          placeholder="app-logs"
          onChange={(e) => {
            onChange({ index: e.target.value })
          }}
        />
        <FieldDescription>{t('form.osIndexHint')}</FieldDescription>
      </Field>
      <Field>
        <FieldLabel htmlFor="export-os-auth">{t('form.osAuth')}</FieldLabel>
        <NativeSelect
          id="export-os-auth"
          value={values.auth}
          onChange={(e) => {
            onChange({ auth: e.target.value as DataExportAuth })
          }}
        >
          <option value="basic">{t('form.osAuthBasic')}</option>
          <option value="apikey">{t('form.osAuthApiKey')}</option>
          <option value="bearer">{t('form.osAuthBearer')}</option>
        </NativeSelect>
        <FieldDescription>{t('form.osAuthHint')}</FieldDescription>
      </Field>
      {values.auth === 'basic' ? (
        <Field>
          <FieldLabel htmlFor="export-os-user">
            {t('form.osUsername')}
          </FieldLabel>
          <Input
            id="export-os-user"
            autoComplete="off"
            value={values.username}
            onChange={(e) => {
              onChange({ username: e.target.value })
            }}
          />
        </Field>
      ) : null}
      <Field>
        <FieldLabel htmlFor="export-os-key">{t('form.osKey')}</FieldLabel>
        <Input
          id="export-os-key"
          type="password"
          autoComplete="off"
          value={values.apiKey}
          onChange={(e) => {
            onChange({ apiKey: e.target.value })
          }}
        />
        <FieldDescription>{t('form.osKeyHint')}</FieldDescription>
      </Field>
    </>
  )
}

// ref: 36868d86925c
