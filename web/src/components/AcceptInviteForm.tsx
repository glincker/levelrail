import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { Link } from '@tanstack/react-router'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import {
  EyeGlassIcon,
  EyeOffGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useBrand } from '../hooks/useBrand'
import { formatDateTime } from '../lib/formatDate'
import { MIN_PASSWORD_LENGTH } from '../lib/passwordStrength'
import { formatRelativeTime } from '../lib/relativeTime'
import {
  useAcceptInvite,
  useInvitePreview,
  type InvitePreview,
} from '../queries/invites'
import { PasswordStrengthMeter } from './account/PasswordStrengthMeter'
import { UserAvatar } from './UserAvatar'
import { Button, buttonVariants } from './ui/button'
import { Input } from './ui/input'
import { Field, FieldError, FieldGroup, FieldLabel } from './ui/field'
import { Alert, AlertDescription } from './ui/alert'
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip'
import { Display, Lede } from './ui/typography'

// Roles with an owner-approved explanation; custom roles show their name only.
const EXPLAINED_ROLES = ['viewer', 'operator', 'admin'] as const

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

type DeadState = 'missing' | 'invalid' | 'expired' | 'used' | 'exists'

function DeadInvite({ state }: { state: DeadState }) {
  const { t } = useTranslation('signIn')
  const [title, body] = {
    missing: [t('invite.invalidTitle'), t('invite.missingToken')],
    invalid: [t('invite.invalidTitle'), t('invite.invalid')],
    expired: [t('invite.expiredTitle'), t('invite.expired')],
    used: [t('invite.usedTitle'), t('invite.used')],
    exists: [t('invite.existsTitle'), t('invite.exists')],
  }[state]
  return (
    <div role="alert" className="space-y-4">
      <TriangleAlertGlassIcon className="text-tone-warning" size="2.5em" />
      <div className="space-y-2">
        <Display as="h1" size="greeting">
          {title}
        </Display>
        <Lede>{body}</Lede>
      </div>
      <Link to="/login" className={buttonVariants({ className: 'w-full' })}>
        {t('invite.back')}
      </Link>
    </div>
  )
}

function InviteSummary({ invite }: { invite: InvitePreview }) {
  const { t } = useTranslation(['signIn', 'connectSetup'])
  const [now] = useState(() => Date.now())
  const explained = EXPLAINED_ROLES.find((r) => r === invite.role)
  const exact = formatDateTime(invite.expires_at, {
    dateStyle: 'full',
    timeStyle: 'short',
  })
  return (
    <div className="space-y-3 rounded-lg border border-border/60 p-3 text-sm">
      <div className="flex items-center gap-3">
        <UserAvatar name={invite.email} size="md" />
        <div className="min-w-0">
          <p className="text-xs text-muted-foreground">{t('invite.account')}</p>
          <p className="font-medium break-all">{invite.email}</p>
        </div>
      </div>
      {invite.role ? (
        <div>
          <p className="font-medium">
            {t('invite.role', {
              role: explained
                ? t(`connectSetup:invite.roles.${explained}.label`)
                : invite.role,
            })}
          </p>
          {explained ? (
            <p className="text-muted-foreground">
              {t(`connectSetup:invite.roles.${explained}.caption`)}
            </p>
          ) : null}
        </div>
      ) : null}
      <Tooltip>
        <TooltipTrigger
          render={<button type="button" />}
          className="text-xs text-muted-foreground underline decoration-dotted underline-offset-4"
        >
          <time dateTime={invite.expires_at}>
            {t('invite.expires', {
              when: formatRelativeTime(invite.expires_at, now),
            })}
          </time>
          <span className="sr-only">{exact}</span>
        </TooltipTrigger>
        <TooltipContent>{exact}</TooltipContent>
      </Tooltip>
    </div>
  )
}

// token comes from the invite link, never typed by hand. On success
// useAcceptInvite signs the person in and navigates home.
export function AcceptInviteForm({ token }: { token: string | undefined }) {
  // Every namespace up front: a late load would suspend and drop typed input.
  const { t } = useTranslation([
    'signIn',
    'connectSetup',
    'settings',
    'account',
  ])
  const brand = useBrand()
  const acceptInvite = useAcceptInvite()
  const preview = useInvitePreview(token ?? '')
  const [visible, setVisible] = useState(false)
  const [lapsed, setLapsed] = useState(false)
  const { register, handleSubmit, formState, control } =
    useForm<AcceptInviteValues>({
      resolver: zodResolver(
        acceptInviteSchema(
          t('invite.tooShort', { min: MIN_PASSWORD_LENGTH }),
          t('invite.mismatch'),
        ),
      ),
      defaultValues: { password: '', confirmPassword: '' },
    })
  const password = useWatch({ control, name: 'password' })
  const confirm = useWatch({ control, name: 'confirmPassword' })

  const onSubmit = handleSubmit((values) => {
    if (!token) return
    acceptInvite.mutate(
      { token, password: values.password },
      {
        onError: () => {
          const expiresAt = preview.data?.expires_at
          setLapsed(!!expiresAt && Date.parse(expiresAt) <= Date.now())
        },
      },
    )
  })

  if (!token) return <DeadInvite state="missing" />
  // Only a definite "not usable" hides the form: accept still decides on any other failure.
  if (preview.error?.status === 404) return <DeadInvite state="invalid" />
  if (acceptInvite.error?.status === 409) return <DeadInvite state="exists" />
  if (acceptInvite.error?.message === 'invalid or expired invite') {
    return <DeadInvite state={lapsed ? 'expired' : 'used'} />
  }

  const toggleLabel = visible
    ? t('invite.hidePassword')
    : t('invite.showPassword')

  return (
    <>
      <div className="space-y-2">
        <Display as="h1" size="greeting">
          {t('invite.title', { name: brand.ShortName || brand.Name })}
        </Display>
        <Lede>{t('invite.description')}</Lede>
      </div>
      {preview.data ? <InviteSummary invite={preview.data} /> : null}
      <form
        onSubmit={(e) => {
          void onSubmit(e)
        }}
        className="space-y-4"
      >
        <input
          type="hidden"
          autoComplete="username"
          value={preview.data?.email ?? ''}
          readOnly
        />
        <FieldGroup>
          <Field data-invalid={formState.errors.password ? true : undefined}>
            <FieldLabel htmlFor="invite-password">
              {t('invite.password')}
            </FieldLabel>
            <div className="flex gap-2">
              <Input
                id="invite-password"
                type={visible ? 'text' : 'password'}
                autoComplete="new-password"
                aria-invalid={!!formState.errors.password}
                {...register('password')}
              />
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label={toggleLabel}
                aria-pressed={visible}
                onClick={() => setVisible((v) => !v)}
              >
                {visible ? (
                  <EyeOffGlassIcon className="size-5" />
                ) : (
                  <EyeGlassIcon className="size-5" />
                )}
              </Button>
            </div>
            <FieldError errors={[formState.errors.password]} />
            <PasswordStrengthMeter password={password} />
          </Field>
          <Field
            data-invalid={formState.errors.confirmPassword ? true : undefined}
          >
            <FieldLabel htmlFor="invite-confirm-password">
              {t('invite.confirm')}
            </FieldLabel>
            <Input
              id="invite-confirm-password"
              type={visible ? 'text' : 'password'}
              autoComplete="new-password"
              aria-invalid={!!formState.errors.confirmPassword}
              {...register('confirmPassword')}
            />
            {formState.errors.confirmPassword ? (
              <FieldError errors={[formState.errors.confirmPassword]} />
            ) : (
              <p role="status" className="text-xs text-muted-foreground">
                {confirm === ''
                  ? ''
                  : confirm === password
                    ? t('invite.match')
                    : t('invite.noMatch')}
              </p>
            )}
          </Field>
        </FieldGroup>

        {acceptInvite.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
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
      <Link
        to="/login"
        className="text-center text-sm text-muted-foreground hover:text-foreground"
      >
        {t('invite.back')}
      </Link>
    </>
  )
}
