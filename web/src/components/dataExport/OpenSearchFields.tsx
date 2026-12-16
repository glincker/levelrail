import { useTranslation } from 'react-i18next'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'

export interface OpenSearchValues {
  index: string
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
        <FieldLabel htmlFor="export-os-user">{t('form.osUsername')}</FieldLabel>
        <Input
          id="export-os-user"
          autoComplete="off"
          value={values.username}
          onChange={(e) => {
            onChange({ username: e.target.value })
          }}
        />
      </Field>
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
