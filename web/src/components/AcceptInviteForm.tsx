import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { formatDateTime } from '../lib/formatDate'
import { useAcceptInvite, useInvitePreview } from '../queries/invites'
import { Button } from './ui/button'
import { Input } from './ui/input'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from './ui/field'
import { Alert, AlertDescription } from './ui/alert'

// Mirrors internal/api's minPasswordLength (8), the same client-side
// head start ResetPasswordForm gives.
const MIN_PASSWORD_LENGTH = 8

function acceptInviteSchema(tooShort: string, mismatch: string) {
  return z
    .object({
      password: z.string().min(MIN_PASSWORD_LENGTH, tooShort),
      confirmPassword: z.string(),
    })
    .refine((data) => data.password === data.confirmPassword, {
      message: mismatch,
      path: ['confirmPassword'],
    })
}

type AcceptInviteValues = z.infer<ReturnType<typeof acceptInviteSchema>>

// token comes from the invite link (routes/accept-invite.tsx),
// never typed by hand. On success the caller is signed straight in
// (useAcceptInvite navigates to "/"), matching RegisterForm's own
// self-service account creation flow.
export function AcceptInviteForm({ token }: { token: string }) {
  const { t } = useTranslation('signIn')
  const acceptInvite = useAcceptInvite()
  const preview = useInvitePreview(token)
  const { register, handleSubmit, formState } = useForm<AcceptInviteValues>({
    resolver: zodResolver(
      acceptInviteSchema(
        t('invite.tooShort', { min: MIN_PASSWORD_LENGTH }),
        t('invite.mismatch'),
      ),
    ),
    defaultValues: { password: '', confirmPassword: '' },
  })

  const onSubmit = handleSubmit((values) => {
    acceptInvite.mutate({ token, password: values.password })
  })

  // Only a definite "not usable" hides the form: accept still decides on any other failure.
  if (preview.error?.status === 404) {
    return (
      <Alert variant="destructive">
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription>{t('invite.invalid')}</AlertDescription>
      </Alert>
    )
  }

  return (
    <form
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="space-y-4"
    >
      {preview.data ? (
        <dl className="space-y-1 rounded-lg border border-border/60 p-3 text-sm">
          <div className="flex justify-between gap-3">
            <dt className="text-muted-foreground">{t('invite.account')}</dt>
            <dd className="min-w-0 break-all">{preview.data.email}</dd>
          </div>
          {preview.data.role ? (
            <div className="flex justify-between gap-3">
              <dt className="text-muted-foreground">{t('invite.role')}</dt>
              <dd>{preview.data.role}</dd>
            </div>
          ) : null}
          <div className="flex justify-between gap-3">
            <dt className="text-muted-foreground">{t('invite.expires')}</dt>
            <dd>
              {formatDateTime(preview.data.expires_at, {
                dateStyle: 'medium',
                timeStyle: 'short',
              })}
            </dd>
          </div>
        </dl>
      ) : null}
      <FieldGroup>
        <Field data-invalid={formState.errors.password ? true : undefined}>
          <FieldLabel htmlFor="invite-password">
            {t('invite.password')}
          </FieldLabel>
          <Input
            id="invite-password"
            type="password"
            autoComplete="new-password"
            aria-invalid={!!formState.errors.password}
            {...register('password')}
          />
          {formState.errors.password ? (
            <FieldError errors={[formState.errors.password]} />
          ) : (
            <FieldDescription>
              {t('invite.minLength', { min: MIN_PASSWORD_LENGTH })}
            </FieldDescription>
          )}
        </Field>
        <Field
          data-invalid={formState.errors.confirmPassword ? true : undefined}
        >
          <FieldLabel htmlFor="invite-confirm-password">
            {t('invite.confirm')}
          </FieldLabel>
          <Input
            id="invite-confirm-password"
            type="password"
            autoComplete="new-password"
            aria-invalid={!!formState.errors.confirmPassword}
            {...register('confirmPassword')}
          />
          <FieldError errors={[formState.errors.confirmPassword]} />
        </Field>
      </FieldGroup>

      {acceptInvite.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{acceptInvite.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <Button
        type="submit"
        className="w-full"
        disabled={acceptInvite.isPending}
      >
        {acceptInvite.isPending ? t('invite.submitting') : t('invite.submit')}
      </Button>
    </form>
  )
}
