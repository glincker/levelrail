import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import {
  ChevronDownGlassIcon,
  CircleCheckGlassIcon,
  CircleQuestionMarkGlassIcon,
  ClipboardPasteGlassIcon,
  CopyGlassIcon,
  EyeGlassIcon,
  EyeOffGlassIcon,
  KeyGlassIcon,
  LockGlassIcon,
  ShieldCheckGlassIcon,
  TriangleAlertGlassIcon,
  UserGlassIcon,
  WandSparklesGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { copyText } from '@/lib/clipboard'
import { useRegister } from '../queries/auth'
import { useBrand } from '../hooks/useBrand'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { loginOptionsQueryOptions } from '../queries/signIn'
import { containerCommand, recoveryCommand } from '../lib/cliCommand'
import {
  MAX_USERNAME_BYTES,
  SUGGESTED_USERNAMES,
  generatePassword,
  usernameProblem,
} from '../lib/adminAccount'
import { NO_AUTOFILL } from '../lib/noAutofill'
import { setupTokenFromLink } from '../lib/setupTokenHash'
import { AuthInput, AuthInputAction } from './auth/AuthInput'
import { PasswordStrengthBar } from './auth/PasswordStrengthBar'
import { CopyLine } from './LockedOutDialog'
import { Button } from './ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
} from './ui/field'
import { DisclosurePanel } from './ui/inline-disclosure'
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

const FIELD_ORDER = [
  'setupToken',
  'username',
  'password',
  'confirmPassword',
] as const satisfies readonly (keyof RegisterFormValues)[]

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
  const {
    register,
    handleSubmit,
    formState,
    control,
    getValues,
    setValue,
    setFocus,
  } = useForm<RegisterFormValues>({
    resolver: zodResolver(registerSchema(t)),
    defaultValues: {
      setupToken: initialSetupToken,
      username: SUGGESTED_USERNAMES[0],
      password: '',
      confirmPassword: '',
    },
  })
  const { errors, isSubmitted, touchedFields } = formState
  const setupToken = useWatch({ control, name: 'setupToken' })
  const username = useWatch({ control, name: 'username' })
  const password = useWatch({ control, name: 'password' })
  const confirm = useWatch({ control, name: 'confirmPassword' })

  // A token that came from a link needs no typing, so it folds into one row.
  const [tokenFromLink, setTokenFromLink] = useState(initialSetupToken !== '')
  const [helpOpen, setHelpOpen] = useState(initialSetupToken === '')
  const [pasteFailed, setPasteFailed] = useState(false)
  const [visible, setVisible] = useState(false)
  const [capsLock, setCapsLock] = useState(false)
  const [generated, setGenerated] = useState<string | null>(null)
  const helpId = useId()
  const focusToken = useRef(false)

  useEffect(() => {
    // Never pull focus from something the person already reached, such as a link they followed here.
    if (document.activeElement === document.body) {
      setFocus(initialSetupToken ? 'password' : 'setupToken')
    }
  }, [initialSetupToken, setFocus])

  useEffect(() => {
    if (!tokenFromLink && focusToken.current) {
      focusToken.current = false
      setFocus('setupToken')
    }
  }, [tokenFromLink, setFocus])

  function editToken() {
    focusToken.current = true
    setTokenFromLink(false)
  }

  function submitForm(values: RegisterFormValues) {
    // Password managers only offer to save a field that is masked on submit.
    setVisible(false)
    registerAdmin.mutate(values, {
      onError: (error) => {
        if (error.status !== 403) return
        editToken()
        setHelpOpen(true)
      },
    })
  }

  const nextEmptyAfter = (name: keyof RegisterFormValues) =>
    FIELD_ORDER.slice(FIELD_ORDER.indexOf(name) + 1).find(
      (next) => getValues(next) === '',
    )

  // Enter walks to the next empty field and submits once nothing is left to fill.
  function enterToNext(
    e: KeyboardEvent<HTMLInputElement>,
    name: keyof RegisterFormValues,
  ) {
    if (e.key !== 'Enter' || e.nativeEvent.isComposing) return
    const next = nextEmptyAfter(name)
    if (next) {
      e.preventDefault()
      setFocus(next)
    }
  }

  function fill(name: keyof RegisterFormValues, value: string) {
    setValue(name, value, { shouldDirty: true, shouldValidate: isSubmitted })
  }

  function takeToken(text: string) {
    const token = setupTokenFromLink(text)
    setPasteFailed(false)
    fill('setupToken', token ?? text.trim())
    if (token) {
      setTokenFromLink(true)
      setHelpOpen(false)
    }
    setFocus(nextEmptyAfter('setupToken') ?? 'confirmPassword')
  }

  async function pasteToken() {
    try {
      const text = await navigator.clipboard.readText()
      if (text.trim() !== '') takeToken(text)
    } catch {
      setPasteFailed(true)
      setFocus('setupToken')
    }
  }

  function fillGenerated() {
    const next = generatePassword()
    fill('password', next)
    fill('confirmPassword', next)
    setGenerated(next)
    setVisible(true)
  }

  const adminAlreadyExists =
    registerAdmin.isError && registerAdmin.error.status === 409
  // Stays marked only until the refused token is edited.
  const tokenRefused =
    registerAdmin.isError &&
    registerAdmin.error.status === 403 &&
    registerAdmin.variables.setupToken === setupToken.trim()

  const nameProblem = usernameProblem(username)
  const usernameError =
    errors.username ??
    (nameProblem
      ? {
          message:
            nameProblem === 'long'
              ? t('register.usernameLong', { max: MAX_USERNAME_BYTES })
              : t('register.usernameCharacters'),
        }
      : undefined)

  const longEnough = password.length >= MIN_PASSWORD_LENGTH
  const passwordError =
    errors.password ??
    (password !== '' && !longEnough && touchedFields.password
      ? { message: t('register.passwordShort', { min: MIN_PASSWORD_LENGTH }) }
      : undefined)

  const matches = confirm !== '' && confirm === password
  // A half typed match is not a mistake yet; the first wrong character is.
  const confirmError = matches
    ? undefined
    : (errors.confirmPassword ??
      (confirm !== '' &&
      (!password.startsWith(confirm) || touchedFields.confirmPassword)
        ? { message: t('register.mismatch') }
        : undefined))

  const showsGenerated = generated !== null && password === generated
  const canPaste = typeof navigator.clipboard?.readText === 'function'
  const visibilityAction = (
    <AuthInputAction
      key="visibility"
      icon={visible ? EyeOffGlassIcon : EyeGlassIcon}
      label={visible ? t('invite.hidePassword') : t('invite.showPassword')}
      onClick={() => {
        setVisible((v) => !v)
      }}
    />
  )
  const helpToggle = tokenFromLink ? (
    <Button
      type="button"
      variant="ghost"
      size="icon-xs"
      className="text-muted-foreground"
      aria-label={t('register.tokenHelp')}
      title={t('register.tokenHelp')}
      aria-expanded={helpOpen}
      aria-controls={helpId}
      onClick={() => {
        setHelpOpen((open) => !open)
      }}
    >
      <CircleQuestionMarkGlassIcon aria-hidden="true" className="size-4.5" />
    </Button>
  ) : (
    <Button
      type="button"
      variant="ghost"
      size="xs"
      className="text-muted-foreground"
      aria-expanded={helpOpen}
      aria-controls={helpId}
      onClick={() => {
        setHelpOpen((open) => !open)
      }}
    >
      {t('register.tokenHelp')}
      <ChevronDownGlassIcon
        aria-hidden="true"
        className={cn(
          'transition-transform motion-reduce:transition-none',
          helpOpen && 'rotate-180',
        )}
      />
    </Button>
  )

  return (
    <form
      onSubmit={(e) => {
        void handleSubmit(submitForm)(e)
      }}
      className="space-y-4"
    >
      <FieldGroup>
        <div>
          {tokenFromLink ? (
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-lg bg-muted/60 py-1.5 pr-1.5 pl-3 text-sm">
              <KeyGlassIcon
                aria-hidden="true"
                className="size-4.5 text-muted-foreground"
              />
              <span className="font-medium">{t('register.token')}</span>
              <span className="inline-flex items-center gap-1 text-xs text-tone-success">
                <CircleCheckGlassIcon aria-hidden="true" className="size-4" />
                {t('register.tokenFromLink')}
              </span>
              <span className="ml-auto flex items-center">
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  onClick={editToken}
                >
                  {t('register.tokenChange')}
                </Button>
                {helpToggle}
              </span>
            </div>
          ) : (
            <Field
              data-invalid={
                errors.setupToken || tokenRefused ? true : undefined
              }
            >
              <div className="flex items-center justify-between gap-2">
                <FieldLabel htmlFor="register-setup-token">
                  {t('register.token')}
                </FieldLabel>
                {helpToggle}
              </div>
              <AuthInput
                id="register-setup-token"
                icon={KeyGlassIcon}
                {...NO_AUTOFILL}
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                enterKeyHint="next"
                placeholder={t('register.tokenPlaceholder')}
                className="font-mono placeholder:font-sans"
                aria-invalid={!!errors.setupToken || tokenRefused}
                onKeyDown={(e) => {
                  enterToNext(e, 'setupToken')
                }}
                {...register('setupToken', {
                  onChange: () => {
                    const typed = getValues('setupToken')
                    if (setupTokenFromLink(typed)) takeToken(typed)
                  },
                })}
                actions={
                  canPaste ? (
                    <AuthInputAction
                      icon={ClipboardPasteGlassIcon}
                      label={t('register.tokenPaste')}
                      onClick={() => {
                        void pasteToken()
                      }}
                    />
                  ) : null
                }
              />
              {errors.setupToken ? (
                <FieldError errors={[errors.setupToken]} />
              ) : pasteFailed ? (
                <FieldDescription role="status" className="text-xs">
                  {t('register.pasteFailed')}
                </FieldDescription>
              ) : null}
            </Field>
          )}
          <DisclosurePanel id={helpId} open={helpOpen}>
            <div className="space-y-1.5 pt-2 text-xs text-muted-foreground">
              <p>{t(inContainer ? 'setup.logHint' : 'setup.tokenHint')}</p>
              <CopyLine
                value={
                  inContainer
                    ? containerCommand(brand, 'setup-token', installKind)
                    : recoveryCommand(brand, 'setup-token', localVM)
                }
              />
              {inContainer ? (
                <>
                  <p>
                    {t(
                      installKind === 'synology'
                        ? 'setup.synology'
                        : 'setup.containerName',
                    )}
                  </p>
                  <p>{t('setup.presetAdmin')}</p>
                </>
              ) : null}
            </div>
          </DisclosurePanel>
        </div>

        <Field data-invalid={usernameError ? true : undefined}>
          <div className="flex items-center justify-between gap-2">
            <FieldLabel htmlFor="register-username">
              {t('register.username')}
            </FieldLabel>
            <div
              role="group"
              aria-label={t('register.usernameSuggestions')}
              className="flex gap-1"
            >
              {SUGGESTED_USERNAMES.map((name) => (
                <Button
                  key={name}
                  type="button"
                  variant={username === name ? 'secondary' : 'ghost'}
                  size="xs"
                  aria-pressed={username === name}
                  onClick={() => {
                    fill('username', name)
                  }}
                >
                  {name}
                </Button>
              ))}
            </div>
          </div>
          <AuthInput
            id="register-username"
            icon={UserGlassIcon}
            autoComplete="username"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            enterKeyHint="next"
            valid={username.trim() !== '' && !usernameError}
            aria-invalid={!!usernameError}
            onKeyDown={(e) => {
              enterToNext(e, 'username')
            }}
            {...register('username')}
          />
          {usernameError ? (
            <FieldError errors={[usernameError]} />
          ) : (
            <FieldDescription className="text-xs">
              {t('register.usernameHint')}
            </FieldDescription>
          )}
        </Field>

        <div className="grid gap-4 @md/field-group:grid-cols-2">
          <Field data-invalid={passwordError ? true : undefined}>
            <FieldLabel htmlFor="register-password">
              {t('register.password')}
            </FieldLabel>
            <AuthInput
              id="register-password"
              icon={LockGlassIcon}
              type={visible ? 'text' : 'password'}
              autoComplete="new-password"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              enterKeyHint="next"
              aria-invalid={!!passwordError}
              onKeyDown={(e) => {
                enterToNext(e, 'password')
              }}
              onKeyUp={(e) => {
                setCapsLock(e.getModifierState('CapsLock'))
              }}
              {...register('password')}
              actions={[
                <AuthInputAction
                  key="generate"
                  icon={WandSparklesGlassIcon}
                  label={t('register.generate')}
                  onClick={fillGenerated}
                />,
                visibilityAction,
              ]}
            />
            {passwordError ? (
              <FieldError errors={[passwordError]} />
            ) : password === '' ? (
              <FieldDescription className="text-xs">
                {t('register.minLength', { min: MIN_PASSWORD_LENGTH })}
              </FieldDescription>
            ) : (
              <PasswordStrengthBar password={password} />
            )}
          </Field>
          <Field data-invalid={confirmError ? true : undefined}>
            <FieldLabel htmlFor="register-confirm-password">
              {t('register.confirm')}
            </FieldLabel>
            <AuthInput
              id="register-confirm-password"
              icon={ShieldCheckGlassIcon}
              type={visible ? 'text' : 'password'}
              autoComplete="new-password"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              enterKeyHint="done"
              valid={matches}
              aria-invalid={!!confirmError}
              onKeyUp={(e) => {
                setCapsLock(e.getModifierState('CapsLock'))
              }}
              {...register('confirmPassword')}
            />
            {confirmError ? (
              <FieldError errors={[confirmError]} />
            ) : (
              <p
                role="status"
                className="min-h-5 text-xs text-muted-foreground"
              >
                {matches ? t('invite.match') : null}
              </p>
            )}
          </Field>
        </div>
      </FieldGroup>

      <div role="status" className="-mt-2 space-y-2">
        {capsLock ? (
          <p className="flex items-center gap-1.5 text-xs text-tone-warning">
            <TriangleAlertGlassIcon aria-hidden="true" className="size-4" />
            {t('login.capsLock')}
          </p>
        ) : null}
        {showsGenerated ? (
          <div className="flex items-center justify-between gap-2 rounded-lg bg-tone-success-soft py-1 pr-1 pl-3 text-xs">
            {t('register.generated')}
            <Button
              type="button"
              variant="ghost"
              size="xs"
              onClick={() => {
                void copyText(generated)
              }}
            >
              <CopyGlassIcon aria-hidden="true" />
              {t('register.generatedCopy')}
            </Button>
          </div>
        ) : null}
      </div>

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
