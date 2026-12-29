import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'

export function WebhookAuthField({
  id,
  value,
  onChange,
  placeholder,
  error,
}: Readonly<{
  id: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
  error?: string
}>) {
  const tUi = useUntypedNamespaceT('alertUi')
  return (
    <Field>
      <FieldLabel htmlFor={id}>{tUi('channelForm.authToken')}</FieldLabel>
      <Input
        id={id}
        type="password"
        autoComplete="off"
        value={value}
        placeholder={placeholder}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
      {error ? <FieldError errors={[{ message: error }]} /> : null}
      <FieldHint>{tUi('channelForm.authTokenHint')}</FieldHint>
    </Field>
  )
}

// ref: a6cf2919b15e
