import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useRegister } from '../queries/auth'
import { useBrand } from '../hooks/useBrand'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { loginOptionsQueryOptions } from '../queries/signIn'
import { containerCommand, recoveryCommand } from '../lib/cliCommand'
import { CopyLine } from './LockedOutDialog'
import { Button } from './ui/button'
import { Input } from './ui/input'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from './ui/field'
import { Alert, AlertDescription, AlertTitle } from './ui/alert'

// Mirrors internal/api/auth.go's minPasswordLength; the server's check still wins.
const MIN_PASSWORD_LENGTH = 8

function registerSchema(t: TFunction<'signIn'>) {
  return z
    .object({
      setupToken: z.string().trim().min(1, t('register.tokenRequired')),
      username: z.string().trim().min(1, t('register.usernameRequired')),
      password: z
        .string()
        .min(
          MIN_PASSWORD_LENGTH,
          t('register.passwordShort', { min: MIN_PASSWORD_LENGTH }),
        ),
      confirmPassword: z.string(),
    })
    .refine((data) => data.password === data.confirmPassword, {
      message: t('register.mismatch'),
      path: ['confirmPassword'],
    })
}

type RegisterFormValues = z.infer<ReturnType<typeof registerSchema>>

// First-run admin setup. The setup token comes from the installer's
// summary or the control plane's setup-token subcommand; a 409 means an
// admin already exists, so this offers to switch to Sign in.
export function RegisterForm({
  onSwitchToSignIn,
  initialSetupToken = '',
}: {
  onSwitchToSignIn: () => void
  initialSetupToken?: string
}) {
  const registerAdmin = useRegister()
  const brand = useBrand()
  const { t } = useTranslation('signIn')
  const options = useQuery(loginOptionsQueryOptions()).data
  const localVM = options?.local_vm === true
  const installKind = options?.install_kind
  const inContainer = installKind === 'container' || installKind === 'synology'
  const { register, handleSubmit, formState } = useForm<RegisterFormValues>({
    resolver: zodResolver(registerSchema(t)),
    defaultValues: {
      setupToken: initialSetupToken,
      username: '',
      password: '',
      confirmPassword: '',
    },
  })

  const onSubmit = handleSubmit((values) => {
    registerAdmin.mutate(values)
  })

  const adminAlreadyExists =
    registerAdmin.isError && registerAdmin.error.status === 409

  return (
    <form
      onSubmit={(e) => {
        void onSubmit(e)
      }}
      className="mt-4 space-y-4"
    >
      <FieldGroup>
        <Field data-invalid={formState.errors.setupToken ? true : undefined}>
          <FieldLabel htmlFor="register-setup-token">
            {t('register.token')}
          </FieldLabel>
          <Input
            id="register-setup-token"
            autoComplete="off"
            spellCheck={false}
            className="font-mono"
            aria-invalid={!!formState.errors.setupToken}
            {...register('setupToken')}
          />
          {formState.errors.setupToken ? (
            <FieldError errors={[formState.errors.setupToken]} />
          ) : (
            <>
              <FieldDescription>
                {t(inContainer ? 'setup.logHint' : 'setup.tokenHint')}
              </FieldDescription>
              <CopyLine
                value={
                  inContainer
                    ? containerCommand(brand, 'setup-token')
                    : recoveryCommand(brand, 'setup-token', localVM)
                }
              />
              {inContainer ? (
                <>
                  <FieldDescription>
                    {t('setup.containerName')}
                  </FieldDescription>
                  {installKind === 'synology' ? (
                    <FieldDescription>{t('setup.synology')}</FieldDescription>
                  ) : null}
                  <FieldDescription>{t('setup.presetAdmin')}</FieldDescription>
                </>
              ) : null}
            </>
          )}
        </Field>
        <Field data-invalid={formState.errors.username ? true : undefined}>
          <FieldLabel htmlFor="register-username">
            {t('register.username')}
          </FieldLabel>
          <Input
            id="register-username"
            autoComplete="username"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            aria-invalid={!!formState.errors.username}
            {...register('username')}
          />
          <FieldError errors={[formState.errors.username]} />
        </Field>
        <Field data-invalid={formState.errors.password ? true : undefined}>
          <FieldLabel htmlFor="register-password">
            {t('register.password')}
          </FieldLabel>
          <Input
            id="register-password"
            type="password"
            autoComplete="new-password"
            aria-invalid={!!formState.errors.password}
            {...register('password')}
          />
          {formState.errors.password ? (
            <FieldError errors={[formState.errors.password]} />
          ) : (
            <FieldDescription>
              {t('register.minLength', { min: MIN_PASSWORD_LENGTH })}
            </FieldDescription>
          )}
        </Field>
        <Field
          data-invalid={formState.errors.confirmPassword ? true : undefined}
        >
          <FieldLabel htmlFor="register-confirm-password">
            {t('register.confirm')}
          </FieldLabel>
          <Input
            id="register-confirm-password"
            type="password"
            autoComplete="new-password"
            aria-invalid={!!formState.errors.confirmPassword}
            {...register('confirmPassword')}
          />
          <FieldError errors={[formState.errors.confirmPassword]} />
        </Field>
      </FieldGroup>

      {adminAlreadyExists ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertTitle>{t('register.exists')}</AlertTitle>
          <AlertDescription>
            <button
              type="button"
              onClick={onSwitchToSignIn}
              className="underline underline-offset-4"
            >
              {t('register.switchToSignIn')}
            </button>
          </AlertDescription>
        </Alert>
      ) : registerAdmin.isError ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{registerAdmin.error.message}</AlertDescription>
        </Alert>
      ) : null}

      <Button
        type="submit"
        className="w-full"
        disabled={registerAdmin.isPending}
      >
        {registerAdmin.isPending
          ? t('register.submitting')
          : t('register.submit')}
      </Button>
    </form>
  )
}
