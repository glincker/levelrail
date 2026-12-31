import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { LoadError } from '@/components/LoadError'
import { ApiError, readErrorMessage } from '../../lib/apiError'

// Renders nothing unless this template can run on a database that already exists.
export function ExistingDatabasePicker({
  templateId,
  value,
  onChange,
}: {
  templateId: string
  value: string
  onChange: (database: string) => void
}) {
  const { t } = useTranslation('compose')
  const options = useQuery({
    queryKey: ['existingDatabases', templateId],
    retry: false,
    queryFn: async ({ signal }) => {
      const res = await fetch(
        `/api/v1/service-templates/${encodeURIComponent(templateId)}/existing-databases`,
        { signal },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch databases failed: ${res.status}`),
        )
      }
      return ((await res.json()) as { databases?: string[] }).databases ?? []
    },
  })
  if (options.isError) {
    return (
      <LoadError
        title={t('install.existingDatabase')}
        error={options.error}
        onRetry={() => void options.refetch()}
      />
    )
  }
  if (!Array.isArray(options.data) || options.data.length === 0) return null

  return (
    <Field>
      <FieldLabel htmlFor="template-existing-database">
        {t('install.existingDatabase')}
      </FieldLabel>
      <select
        id="template-existing-database"
        className="h-9 w-full rounded-md border border-border bg-background px-2 text-sm"
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      >
        <option value="">{t('install.bundledDatabase')}</option>
        {options.data.map((name) => (
          <option key={name} value={name}>
            {name}
          </option>
        ))}
      </select>
      <FieldHint>{t('install.existingDatabaseHint')}</FieldHint>
    </Field>
  )
}

// ref: 9cd7a52fe350
