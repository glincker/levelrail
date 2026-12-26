import { useMemo } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { Link, useNavigate } from '@tanstack/react-router'
import { CircleCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useResetPassword } from '../queries/passwordReset'
import { Button, buttonVariants } from './ui/button'
import { Input } from './ui/input'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from './ui/field'
import { Alert, AlertDescription, AlertTitle } from './ui/alert'

// Mirrors internal/api/account.go's minPasswordLength (8), the same
// client-side head start ChangePasswordCard/RegisterForm already give.
const MIN_PASSWORD_LENGTH = 8

// The server's one message for unknown, expired and used tokens alike.
const DEAD_TOKEN_ERROR = 'invalid or expired reset token'

function resetPasswordSchema(tooShort: string, mismatch: string) {
  return z
    .object({
      newPassword: z.string().min(MIN_PASSWORD_LENGTH, tooShort),
      confirmPassword: z.string(),
    })
    .refine((data) => data.newPassword === data.confirmPassword, {
      message: mismatch,
      path: ['confirmPassword'],
    })
}

type ResetPasswordValues = z.infer<ReturnType<typeof resetPasswordSchema>>

export function DeadResetLink({ reason }: { reason: 'missing' | 'invalid' }) {
  const { t } = useTranslation('signIn')
  return (
    <div className="space-y-4">
      <Alert variant="destructive">
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription>
          {reason === 'missing' ? t('reset.missingToken') : t('reset.invalid')}
        </AlertDescription>
      </Alert>
      <Link
        to="/forgot-password"
        className={buttonVariants({ className: 'w-full' })}
      >
        {t('reset.requestNew')}
      </Link>
    </div>
  )
}

// token comes from the reset link (routes/reset-password.tsx), never typed by hand.
export function ResetPasswordForm({ token }: { token: string }) {
  const { t } = useTranslation('signIn')
  const navigate = useNavigate()
  const resetPassword = useResetPassword()
  const schema = useMemo(
    () =>
      resetPasswordSchema(
        t('reset.tooShort', { min: MIN_PASSWORD_LENGTH }),
        t('reset.mismatch'),
      ),
    [t],
  )
  const { register, handleSubmit, formState } = useForm<ResetPasswordValues>({
    resolver: zodResolver(schema),
    defaultValues: { newPassword: '', confirmPassword: '' },
  })

  const onSubmit = handleSubmit((values) => {
    resetPassword.mutate({ token, newPassword: values.newPassword })
  })

  if (resetPassword.isSuccess) {
    return (
      <div className="space-y-4">
        <Alert>
          <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />
          <AlertTitle>{t('reset.doneTitle')}</AlertTitle>
          <AlertDescription>{t('reset.done')}</AlertDescription>
        </Alert>
        <Button
          type="button"
          className="w-full"
          onClick={() => {
            void navigate({ to: '/login' })
          }}
        >
          {t('reset.goToSignIn')}
        </Button>
      </div>
    )
  }

  if (resetPassword.error?.message === DEAD_TOKEN_ERROR) {
    return <DeadResetLink reason="invalid" />
  }

  return (
    <form
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="space-y-4"
    >
      <FieldGroup>
        <Field data-invalid={formState.errors.newPassword ? true : undefined}>
          <FieldLabel htmlFor="reset-new-password">
            {t('reset.newPassword')}
          </FieldLabel>
          <Input
            id="reset-new-password"
            type="password"
            autoComplete="new-password"
            aria-invalid={!!formState.errors.newPassword}
            {...register('newPassword')}
          />
          {formState.errors.newPassword ? (
            <FieldError errors={[formState.errors.newPassword]} />
          ) : (
            <FieldDescription>
              {t('reset.minLength', { min: MIN_PASSWORD_LENGTH })}
            </FieldDescription>
          )}
        </Field>
        <Field
          data-invalid={formState.errors.confirmPassword ? true : undefined}
        >
          <FieldLabel htmlFor="reset-confirm-password">
            {t('reset.confirm')}
          </FieldLabel>
          <Input
            id="reset-confirm-password"
            type="password"
            autoComplete="new-password"
            aria-invalid={!!formState.errors.confirmPassword}
            {...register('confirmPassword')}
          />
          <FieldError errors={[formState.errors.confirmPassword]} />
        </Field>
      </FieldGroup>

      {resetPassword.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{resetPassword.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <Button
        type="submit"
        className="w-full"
        disabled={resetPassword.isPending}
      >
        {resetPassword.isPending ? t('reset.submitting') : t('reset.submit')}
      </Button>
    </form>
  )
}
