import { zodResolver } from '@hookform/resolvers/zod'
import { useId, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { z } from 'zod'
import { LockGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useChangePassword } from '../queries/account'
import { fetchMyCredentials } from '../queries/myCredentials'
import type { TokenResource } from '../types/token'
import { LiveTokensStep } from './account/LiveTokensStep'
import { useSession } from '../queries/security'
import { MIN_PASSWORD_LENGTH } from '../lib/passwordStrength'
import { PasswordStrengthMeter } from './account/PasswordStrengthMeter'
import { Button } from './ui/button'
import { Input } from './ui/input'
import { Field, FieldError, FieldGroup, FieldLabel } from './ui/field'
import { Alert, AlertDescription } from './ui/alert'
import { ModalFooter, ModalShell } from './ui/modal-shell'
import { toast } from './ui/toast'
import { SecurityRow } from './account/AccountCardStates'

// Own file so autoCodeSplitting keeps zod out of the always-loaded bundle.
// MIN_PASSWORD_LENGTH mirrors internal/api/account.go's minPasswordLength;
// the server check still wins if the two drift.
function buildChangePasswordSchema(
  requireCurrentPassword: boolean,
  t: TFunction<'settings'>,
) {
  return z
    .object({
      currentPassword: requireCurrentPassword
        ? z.string().min(1, t('accountPage.password.currentRequired'))
        : z.string(),
      newPassword: z
        .string()
        .min(
          MIN_PASSWORD_LENGTH,
          t('accountPage.password.tooShort', { min: MIN_PASSWORD_LENGTH }),
        ),
      confirmPassword: z.string(),
    })
    .refine((data) => data.newPassword === data.confirmPassword, {
      message: t('accountPage.password.mismatch'),
      path: ['confirmPassword'],
    })
}

type ChangePasswordValues = z.infer<
  ReturnType<typeof buildChangePasswordSchema>
>

// The server collapses "no session" and "wrong current password" into one
// 401 on purpose, so the form surfaces its message as-is.
export function PasswordRow({ id }: { id: string }) {
  const { t } = useTranslation('settings')
  const { data: session } = useSession()
  const [open, setOpen] = useState(false)
  const title = session.has_password
    ? t('accountPage.password.titleChange')
    : t('accountPage.password.titleSet')
  return (
    <SecurityRow
      id={id}
      icon={<LockGlassIcon />}
      title={t('accountPage.signIn.password')}
      on={session.has_password}
      badge={
        session.has_password
          ? t('accountPage.signIn.set')
          : t('accountPage.signIn.notSet')
      }
      actions={
        <Button
          type="button"
          size="sm"
          variant={session.has_password ? 'outline' : 'tinted'}
          aria-label={title}
          onClick={() => setOpen(true)}
        >
          {session.has_password
            ? t('accountPage.signIn.change')
            : t('accountPage.signIn.setAction')}
        </Button>
      }
    >
      {open ? (
        <PasswordModal title={title} onClose={() => setOpen(false)} />
      ) : null}
    </SecurityRow>
  )
}

function PasswordModal({
  title,
  onClose,
}: {
  title: string
  onClose: () => void
}) {
  const { t } = useTranslation('settings')
  const formId = useId()
  const changePassword = useChangePassword()
  const { data: session } = useSession()
  const schema = useMemo(
    () => buildChangePasswordSchema(session.has_password, t),
    [session.has_password, t],
  )
  const { register, handleSubmit, formState, watch } =
    useForm<ChangePasswordValues>({
      resolver: zodResolver(schema),
      defaultValues: {
        currentPassword: '',
        newPassword: '',
        confirmPassword: '',
      },
    })
  const newPassword = watch('newPassword')
  const [liveTokens, setLiveTokens] = useState<TokenResource[] | null>(null)

  async function showLiveTokens() {
    const mine = await fetchMyCredentials().catch(() => null)
    const now = Date.now()
    const live = (mine?.tokens ?? []).filter(
      (token) =>
        !token.revoked_at &&
        (!token.expires_at || Date.parse(token.expires_at) > now),
    )
    if (live.length > 0) setLiveTokens(live)
    else onClose()
  }

  const onSubmit = handleSubmit((values) => {
    changePassword.mutate(values, {
      onSuccess: () => {
        toast.add({
          title: t('accountPage.password.changed'),
          description: t('accountPage.password.changedBody'),
          type: 'success',
        })
        void showLiveTokens()
      },
    })
  })

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="sm"
      title={title}
      subtitle={
        session.has_password
          ? t('accountPage.password.descChange')
          : t('accountPage.password.descSet')
      }
    >
      {liveTokens ? (
        <LiveTokensStep tokens={liveTokens} onDone={onClose} />
      ) : null}
      <form
        hidden={liveTokens !== null}
        id={formId}
        onSubmit={(e) => {
          void onSubmit(e)
        }}
        className="space-y-4"
      >
        <FieldGroup>
          {session.has_password ? (
            <Field
              data-invalid={formState.errors.currentPassword ? true : undefined}
            >
              <FieldLabel htmlFor="account-current-password">
                {t('accountPage.password.current')}
              </FieldLabel>
              <Input
                id="account-current-password"
                type="password"
                autoComplete="current-password"
                aria-invalid={!!formState.errors.currentPassword}
                {...register('currentPassword')}
              />
              <FieldError errors={[formState.errors.currentPassword]} />
            </Field>
          ) : null}
          <Field data-invalid={formState.errors.newPassword ? true : undefined}>
            <FieldLabel htmlFor="account-new-password">
              {t('accountPage.password.new')}
            </FieldLabel>
            <Input
              id="account-new-password"
              type="password"
              autoComplete="new-password"
              aria-invalid={!!formState.errors.newPassword}
              {...register('newPassword')}
            />
            <FieldError errors={[formState.errors.newPassword]} />
            {newPassword ? (
              <PasswordStrengthMeter password={newPassword} />
            ) : null}
          </Field>
          <Field
            data-invalid={formState.errors.confirmPassword ? true : undefined}
          >
            <FieldLabel htmlFor="account-confirm-password">
              {t('accountPage.password.confirm')}
            </FieldLabel>
            <Input
              id="account-confirm-password"
              type="password"
              autoComplete="new-password"
              aria-invalid={!!formState.errors.confirmPassword}
              {...register('confirmPassword')}
            />
            <FieldError errors={[formState.errors.confirmPassword]} />
          </Field>
        </FieldGroup>

        {changePassword.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{changePassword.error.message}</AlertDescription>
          </Alert>
        ) : null}
      </form>
      {liveTokens ? null : (
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('accountPage.twoFactor.cancel')}
          </Button>
          <Button
            type="submit"
            form={formId}
            disabled={changePassword.isPending}
          >
            {changePassword.isPending
              ? t('accountPage.password.saving')
              : session.has_password
                ? t('accountPage.password.submitChange')
                : t('accountPage.password.submitSet')}
          </Button>
        </ModalFooter>
      )}
    </ModalShell>
  )
}
