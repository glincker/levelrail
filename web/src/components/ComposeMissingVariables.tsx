import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { SecretInput } from '@/components/ui/secret-input'
import { Textarea } from '@/components/ui/textarea'
import type { ComposeMissingVariable } from '../queries/compose'

const SECRET_NAME = /PASSWORD|PASSWD|SECRET|TOKEN|PRIVATE|API_?KEY|_KEY$/i

// Inputs for the variables the server said are unset, so the file needs no edit.
export function ComposeMissingVariables({
  missing,
  values,
  onChange,
}: {
  missing: ComposeMissingVariable[]
  values: Record<string, string>
  onChange: (name: string, value: string) => void
}) {
  const { t } = useTranslation('compose')
  if (missing.length === 0) return null
  return (
    <section
      className="space-y-3 rounded-lg border border-border p-3"
      aria-label={t('wizard.variables.title')}
    >
      <Alert>
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription>{t('wizard.variables.intro')}</AlertDescription>
      </Alert>
      {missing.map((v) => {
        const id = `compose-var-${v.name}`
        const ValueInput = SECRET_NAME.test(v.name) ? SecretInput : Input
        return (
          <Field key={v.name}>
            <FieldLabel htmlFor={id} className="font-mono break-all">
              {v.name}
            </FieldLabel>
            {v.multiline ? (
              <Textarea
                id={id}
                className="max-h-48 font-mono"
                spellCheck={false}
                autoFocus={v.name === missing[0]?.name}
                value={values[v.name] ?? ''}
                onChange={(e) => {
                  onChange(v.name, e.target.value)
                }}
              />
            ) : (
              <ValueInput
                id={id}
                autoFocus={v.name === missing[0]?.name}
                value={values[v.name] ?? ''}
                onChange={(e) => {
                  onChange(v.name, e.target.value)
                }}
              />
            )}
            {v.message ? <FieldHint>{v.message}</FieldHint> : null}
          </Field>
        )
      })}
    </section>
  )
}

// ref: b72dd4e47066
