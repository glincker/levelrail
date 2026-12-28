import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import {
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { useNavigate, useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { passwordSet, settlePasswordDue } from '@/lib/passwordDue'
import { passkeyBlock } from '@/lib/passkeyHost'
import { goAfterLogin, useLogout } from '@/queries/auth'
import { passkeyUse, passkeysQueryOptions } from '@/queries/passkeys'
import { loginOptionsQueryOptions } from '@/queries/signIn'
import { twoFactorStatusQueryOptions } from '@/queries/twoFactor'
import { PasswordFields } from '../account/PasswordFields'
import { usePasswordForm } from '../account/usePasswordForm'
import { MiniWizard } from '../onboarding/MiniWizard'
import { Button } from '../ui/button'
import { DelayedFallback } from '../ui/delayed-fallback'
import { Display, Lede } from '../ui/typography'

const TwoFactorStep = lazy(() => import('../onboarding/TwoFactorStep'))
const PasskeysRow = lazy(() =>
  import('../PasskeysCard').then((m) => ({ default: m.PasskeysRow })),
)

type Extra = 'passkeyReview' | 'twoFactor' | 'passkey'

// Passkeys outlive a password reset, so existing ones are shown first: one the owner did not add still
// signs in. Beyond that only what is missing and can work here is offered. A failed read offers nothing:
// these steps are never a lock.
async function missingExtras(client: QueryClient): Promise<Extra[]> {
  const wantsTwoFactor = client
    .fetchQuery(twoFactorStatusQueryOptions())
    .then((s) => !s.enabled)
  const hasPasskeys = client
    .fetchQuery(passkeysQueryOptions())
    .then((keys) => keys.length > 0)
  const wantsPasskey =
    passkeyUse() === 'ready'
      ? Promise.all([
          hasPasskeys,
          client.fetchQuery(loginOptionsQueryOptions()),
        ]).then(
          ([has, options]) =>
            !has &&
            passkeyBlock(
              options,
              window.location.hostname,
              window.isSecureContext,
            ) === null,
        )
      : Promise.resolve(false)
  const [review, twoFactor, passkey] = await Promise.all([
    hasPasskeys.catch(() => false),
    wantsTwoFactor.catch(() => false),
    wantsPasskey.catch(() => false),
  ])
  return [
    ...(review ? (['passkeyReview'] as const) : []),
    ...(twoFactor ? (['twoFactor'] as const) : []),
    ...(passkey ? (['passkey'] as const) : []),
  ]
}

/** SetPasswordWizard replaces a temporary password, then offers the sign-in protection the account lacks. */
export function SetPasswordWizard() {
  const client = useQueryClient()
  const navigate = useNavigate()
  const router = useRouter()
  const [extras, setExtras] = useState<Extra[] | null>(null)
  const leave = () => {
    settlePasswordDue(false)
    goAfterLogin(navigate, router)
  }
  if (extras === null) {
    return (
      <NewPasswordStep
        onDone={async () => {
          const missing = await missingExtras(client)
          if (missing.length > 0) setExtras(missing)
          else leave()
        }}
      />
    )
  }
  return <ExtraSteps extras={extras} onLeave={leave} />
}

function NewPasswordStep({ onDone }: { onDone: () => Promise<void> }) {
  const { t } = useTranslation('signIn')
  const logout = useLogout()
  const [finishing, setFinishing] = useState(false)
  // Only a temporary password leads here, so there always is a current one.
  const form = usePasswordForm(true, () => {
    passwordSet()
    setFinishing(true)
    void onDone()
  })
  const busy = form.pending || finishing
  return (
    <>
      <div className="space-y-1">
        <Display as="h1" size="greeting">
          {t('setPassword.title')}
        </Display>
        <Lede>{t('setPassword.description')}</Lede>
      </div>
      <form onSubmit={form.onSubmit} className="space-y-4">
        <PasswordFields state={form} hasPassword temporary />
        <Button type="submit" className="w-full" disabled={busy}>
          {busy ? t('setPassword.saving') : t('setPassword.submit')}
        </Button>
        <Button
          type="button"
          variant="ghost"
          className="w-full"
          disabled={busy || logout.isPending}
          onClick={() => logout.mutate()}
        >
          {t('setPassword.signOut')}
        </Button>
      </form>
    </>
  )
}

function ExtraSteps({
  extras,
  onLeave,
}: {
  extras: Extra[]
  onLeave: () => void
}) {
  const { t } = useTranslation('signIn')
  const [index, setIndex] = useState(0)
  const intro = useRef<HTMLDivElement>(null)
  // The submitted form is gone, so focus moves to what replaced it.
  useEffect(() => {
    intro.current?.focus()
  }, [])
  const twoFactorOn =
    useQuery({ ...twoFactorStatusQueryOptions(), retry: false }).data
      ?.enabled === true
  const hasPasskey =
    (
      useQuery({
        ...passkeysQueryOptions(),
        retry: false,
        enabled: extras.includes('passkey'),
      }).data ?? []
    ).length > 0
  const step = extras[index]
  const done =
    step === 'passkeyReview' ||
    (step === 'twoFactor' ? twoFactorOn : hasPasskey)
  return (
    <>
      <div ref={intro} tabIndex={-1} className="space-y-1 outline-none">
        <Display as="h1" size="greeting">
          {t('setPassword.doneTitle')}
        </Display>
        <Lede>{t('setPassword.doneBody')}</Lede>
      </div>
      <MiniWizard
        title={t(`setPassword.${step}.title`)}
        hint={t(`setPassword.${step}.hint`)}
        index={index}
        count={extras.length}
        onBack={index > 0 ? () => setIndex(index - 1) : undefined}
      >
        <Suspense fallback={<DelayedFallback />}>
          {step === 'twoFactor' ? (
            <TwoFactorStep />
          ) : (
            <PasskeysRow
              id="set-password-passkey"
              defaultExpanded={step === 'passkeyReview'}
            />
          )}
        </Suspense>
        <div className="flex justify-end">
          <Button
            type="button"
            variant={done ? 'default' : 'outline'}
            onClick={() => {
              if (index + 1 < extras.length) setIndex(index + 1)
              else onLeave()
            }}
          >
            {done ? t('setPassword.continue') : t('setPassword.skip')}
            <ArrowRightGlassIcon
              className="rtl:rotate-180"
              aria-hidden="true"
            />
          </Button>
        </div>
      </MiniWizard>
    </>
  )
}

// ref: e0f1fe2969ac
