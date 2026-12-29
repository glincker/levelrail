import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '../ui/alert'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '../ui/field'
import { Input } from '../ui/input'
import { PasswordStrengthMeter } from './PasswordStrengthMeter'
import type { PasswordFormState } from './usePasswordForm'

/** PasswordFields are the fields of usePasswordForm, for the account page and the set password wizard. */
export function PasswordFields({
  state: { form, error },
  hasPassword,
  temporary = false,
}: {
  state: PasswordFormState
  hasPassword: boolean
  /** The current password is the one a reset on the server printed. */
  temporary?: boolean
}) {
  const { t } = useTranslation('settings')
  const { register, watch, formState } = form
  const { errors } = formState
  const newPassword = watch('newPassword')
  return (
    <>
      <FieldGroup>
        {hasPassword ? (
          <Field data-invalid={errors.currentPassword ? true : undefined}>
            <FieldLabel htmlFor="account-current-password">
              {temporary
                ? t('accountPage.password.temporary')
                : t('accountPage.password.current')}
            </FieldLabel>
            <Input
              id="account-current-password"
              type="password"
              autoComplete="current-password"
              aria-invalid={!!errors.currentPassword}
              aria-describedby={
                temporary ? 'account-current-password-hint' : undefined
              }
              {...register('currentPassword')}
            />
            {temporary ? (
              <FieldDescription id="account-current-password-hint">
                {t('accountPage.password.temporaryHint')}
              </FieldDescription>
            ) : null}
            <FieldError errors={[errors.currentPassword]} />
          </Field>
        ) : null}
        <Field data-invalid={errors.newPassword ? true : undefined}>
          <FieldLabel htmlFor="account-new-password">
            {t('accountPage.password.new')}
          </FieldLabel>
          <Input
            id="account-new-password"
            type="password"
            autoComplete="new-password"
            aria-invalid={!!errors.newPassword}
            {...register('newPassword')}
          />
          <FieldError errors={[errors.newPassword]} />
          {newPassword ? (
            <PasswordStrengthMeter password={newPassword} />
          ) : null}
        </Field>
        <Field data-invalid={errors.confirmPassword ? true : undefined}>
          <FieldLabel htmlFor="account-confirm-password">
            {t('accountPage.password.confirm')}
          </FieldLabel>
          <Input
            id="account-confirm-password"
            type="password"
            autoComplete="new-password"
            aria-invalid={!!errors.confirmPassword}
            {...register('confirmPassword')}
          />
          <FieldError errors={[errors.confirmPassword]} />
        </Field>
      </FieldGroup>

      {error ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
    </>
  )
}

// ref: f3210f00410b
