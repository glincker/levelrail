import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import {
  useUpdateStatusSubPage,
  type StatusSubPage,
} from '../../queries/statusPage'
import { Gate } from './Gate'

const MIN = 8
const MAX = 72

export function StatusSubPagePassword({ page }: { page: StatusSubPage }) {
  const { t } = useTranslation('statusPage')
  const { can } = useAbilities()
  const save = useUpdateStatusSubPage()
  const [password, setPassword] = useState('')
  // The server limits bytes, so non-Latin letters count for more than one.
  const bytes = new TextEncoder().encode(password).length
  const valid = bytes >= MIN && bytes <= MAX
  const inputId = `sp-sub-password-${page.id}`

  const send = (next: string, message: string) => {
    save.mutate(
      { id: page.id, password: next },
      {
        onSuccess: () => {
          setPassword('')
          toast.add({ title: message, type: 'success' })
        },
      },
    )
  }

  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (valid) send(password, t('password.saved'))
      }}
    >
      <Field>
        <FieldLabel htmlFor={inputId}>{t('password.label')}</FieldLabel>
        <Input
          id={inputId}
          type="password"
          autoComplete="new-password"
          value={password}
          maxLength={MAX}
          onChange={(e) => {
            setPassword(e.target.value)
          }}
        />
        <FieldDescription>
          {page.has_password ? t('password.on') : t('password.off')}
        </FieldDescription>
      </Field>
      {bytes > MAX ? (
        <p role="alert" className="text-sm text-destructive">
          {t('password.tooLong')}
        </p>
      ) : null}
      {window.location.protocol === 'http:' ? (
        <p className="text-sm text-muted-foreground">
          {t('password.plainHttp')}
        </p>
      ) : null}
      {save.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {save.error.message}
        </p>
      ) : null}
      <Gate reason={can('write') ? null : t('perm.write')}>
        {({ disabled, describedBy }) => (
          <div className="flex flex-wrap gap-2">
            <Button
              type="submit"
              size="sm"
              variant="outline"
              aria-describedby={describedBy}
              disabled={disabled || !valid || save.isPending}
            >
              {t('password.set')}
            </Button>
            {page.has_password ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                aria-describedby={describedBy}
                disabled={disabled || save.isPending}
                onClick={() => {
                  send('', t('password.removed'))
                }}
              >
                {t('password.remove')}
              </Button>
            ) : null}
          </div>
        )}
      </Gate>
    </form>
  )
}

// ref: 00d684b9221c
