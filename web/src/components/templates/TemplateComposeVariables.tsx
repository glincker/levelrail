import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { Input } from '@/components/ui/input'
import { Field, FieldLabel } from '@/components/ui/field'
import type { SecretPrompt } from '../../lib/composeVariables'

/** Install-time values for a saved template: prompted secrets and generated ones. */
export function TemplateComposeVariables({
  prompts,
  generated,
  values,
  onChange,
}: {
  prompts: SecretPrompt[]
  generated: string[]
  values: Record<string, string>
  onChange: (key: string, value: string) => void
}) {
  const { t } = useTranslation('templates')
  const baseId = useId()
  if (prompts.length === 0 && generated.length === 0) return null

  return (
    <fieldset className="flex flex-col gap-3 rounded-md border border-border p-3">
      <legend className="px-1 text-sm font-medium">
        {t('wizard.variables.title')}
      </legend>
      <div className="grid gap-3 sm:grid-cols-2">
        {prompts.map((p) => {
          const id = `${baseId}-${p.key}`
          return (
            <Field key={p.key}>
              <FieldLabel htmlFor={id}>
                <KeyGlassIcon className="size-5" aria-hidden="true" />
                {t(`wizard.variables.${p.kind}Secret`, { service: p.service })}
              </FieldLabel>
              <Input
                id={id}
                type="password"
                required
                autoComplete="new-password"
                spellCheck={false}
                value={values[p.key] ?? ''}
                onChange={(e) => onChange(p.key, e.target.value)}
              />
            </Field>
          )
        })}
      </div>
      {generated.length > 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('wizard.variables.generated', {
            names: generated.join(', '),
          })}
        </p>
      ) : null}
    </fieldset>
  )
}

// ref: 52e04651069a
