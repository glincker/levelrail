import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Trans, useTranslation } from 'react-i18next'
import { FlaskConicalGlassIcon } from '@thesvg/ui-react'
import { devModeQueryOptions } from '../queries/devMode'
import {
  setupStatusQueryOptions,
  useLogin,
  isApprovalRequired,
  RateLimitError,
  type ApprovalRequiredResponse,
} from '../queries/auth'
import { getLastUsername } from '../lib/authStore'
import { useRetryCountdown } from '../lib/formatWait'
import { RateLimitAlert } from './LoginForm'
import { Button } from './ui/button'
import { TruncatedText } from './ui/TruncatedText'
import { Alert, AlertDescription } from './ui/alert'
import { LevelrailLoader } from './ui/levelrail-loader'
import { SlowLoadHint } from './ui/slow-load-hint'
import { RegisterForm } from './RegisterForm'
import { OAuthButtons } from './OAuthButtons'
import { OAuthErrorBanner } from './OAuthErrorBanner'
import { SsoAutoRedirect } from './SsoAutoRedirect'
import { SignInFlow } from './SignInFlow'
import { SessionLinkPanel } from './SessionLinkPanel'
import { SessionEndedNotice } from './signin/SessionEndedNotice'
import type { SessionEndReason } from '../lib/sessionEndReason'
import { ReturnContextNotice } from './signin/ReturnContextNotice'
import { InsecureConnectionBanner } from './InsecureConnectionBanner'
import { LoginShell } from './LoginShell'
import { Display, Eyebrow, Lede } from './ui/typography'

// Only visitors with a one-time link need it, so it stays out of the login chunk.
const LoginLinkPanel = lazy(() =>
  import('./LoginLinkPanel').then((m) => ({ default: m.LoginLinkPanel })),
)

// internal/api/devmode.go's fixed pair; release builds ignore dev mode entirely (ADR 013).
const DEV_MODE_USERNAME = 'dev'
const DEV_MODE_PASSWORD = 'dev'

// Only a server without an admin loads the first run stage; the plain card stands in when that fails.
const FirstAdminStage = lazy(() =>
  import('./onboarding/FirstAdminStage').catch(() => ({ default: LoginShell })),
)
const RestorePreflight = lazy(() => import('./RestorePreflight'))
const DemoLoginEntry = lazy(() =>
  import('./demo/DemoLoginEntry').then((m) => ({
    default: m.DemoLoginEntry,
  })),
)

const AuthPreview = import.meta.env.DEV
  ? lazy(() => import('../dev/AuthPreview'))
  : null

type LoginTab = 'sign-in' | 'register'

// The login screen for returning operators and first run alike. The setup
// form is picked automatically while the instance has no admin, or when the
// installer's #setup=<token> link was opened. sessionLink, when present
// (a ?session_link=<token> link from "levelrail-cli auth session-link"
// or POST /api/v1/auth/session-links), replaces the sign-in form with
// SessionLinkPanel.
export function LoginScreen({
  setup,
  setupVisit = 0,
  sessionLink,
  onDismissSessionLink,
  loginLink,
  onDismissLoginLink,
  resumeApprovalId,
  sessionEnded = false,
  endReason,
  passwordMode = false,
}: {
  setup?: string
  setupVisit?: number
  sessionLink?: string
  onDismissSessionLink?: () => void
  loginLink?: string
  onDismissLoginLink?: () => void
  resumeApprovalId?: string
  sessionEnded?: boolean
  endReason?: SessionEndReason
  passwordMode?: boolean
}) {
  const { t } = useTranslation('common')
  const { t: tSignIn } = useTranslation('signIn')
  const setupStatus = useQuery(setupStatusQueryOptions())
  const [chosenTab, setTab] = useState<LoginTab | null>(
    setup ? 'register' : null,
  )
  const [seenVisit, setSeenVisit] = useState(setupVisit)
  if (setupVisit !== seenVisit) {
    setSeenVisit(setupVisit)
    setTab('register')
  }
  const tab: LoginTab =
    chosenTab ?? (setupStatus.data?.needs_setup ? 'register' : 'sign-in')
  const isRegister = tab === 'register'
  // Offered only when known to be needed: while loading or failed it leads nowhere.
  const offerSetup = Boolean(setup) || setupStatus.data?.needs_setup === true
  // Without an admin there is nobody to sign in as, so the way out shows only when there may be one.
  const offerSignIn =
    !setupStatus.isPending && setupStatus.data?.needs_setup !== true
  // Once open the stage stays: swapping the frame would drop what is typed.
  const [firstRun, setFirstRun] = useState(false)
  if (setupStatus.data?.needs_setup === true && !firstRun) setFirstRun(true)
  const [username, setUsername] = useState(getLastUsername)
  const [restoring, setRestoring] = useState(false)
  // Both panels stay mounted once seen, so toggling never drops typed input.
  const [restoreOpened, setRestoreOpened] = useState(false)
  const showRestore = restoring && Boolean(setupStatus.data?.needs_setup)
  const restoreTrigger = useRef<HTMLButtonElement>(null)
  const returnFocus = useRef(false)
  useEffect(() => {
    if (restoring || !returnFocus.current) return
    returnFocus.current = false
    restoreTrigger.current?.focus()
  }, [restoring])
  // Optional convenience: never blocks or fails the form.
  const devMode = useQuery(devModeQueryOptions())
  const quickLogin = useLogin()
  const quickWait = useRetryCountdown()
  const [quickApproval, setQuickApproval] =
    useState<ApprovalRequiredResponse | null>(null)

  if (
    AuthPreview &&
    !sessionLink &&
    !loginLink &&
    !setup &&
    !resumeApprovalId &&
    !isRegister
  ) {
    const preview = new URLSearchParams(window.location.search).get('preview')
    if (
      preview === 'oauth' ||
      preview === 'motion' ||
      preview === 'loading' ||
      preview === 'qr' ||
      preview === 'otp' ||
      preview === 'expired' ||
      preview === 'denied'
    ) {
      return (
        <LoginShell>
          <Suspense fallback={<LoginPending />}>
            <AuthPreview key={preview} state={preview} />
          </Suspense>
        </LoginShell>
      )
    }
  }

  const signInContent = (
    <SignInFlow
      key={quickApproval?.approval_id ?? 'flow'}
      initialApproval={quickApproval ?? undefined}
      username={username}
      onUsernameChange={setUsername}
      resumeApprovalId={resumeApprovalId}
      heading={
        <Display as="h1" size="greeting">
          {t('foundation.signIn.returningTitle')}
        </Display>
      }
      hint={
        <Lede>
          <Trans
            t={t}
            i18nKey="foundation.signIn.signInHost"
            components={{
              host: (
                <TruncatedText
                  text={window.location.host}
                  className="inline-block align-bottom font-medium text-foreground"
                />
              ),
            }}
          />
        </Lede>
      }
      providers={<OAuthButtons />}
    />
  )

  if (sessionLink || loginLink) {
    return (
      <LoginShell>
        {loginLink ? (
          <Suspense fallback={<LoginPending />}>
            <LoginLinkPanel
              key={loginLink}
              token={loginLink}
              onDismiss={onDismissLoginLink}
            />
          </Suspense>
        ) : sessionLink ? (
          <div className="space-y-4">
            <SessionLinkPanel
              key={sessionLink}
              token={sessionLink}
              onDismiss={onDismissSessionLink}
            />
          </div>
        ) : null}
      </LoginShell>
    )
  }

  const screen = (
    <>
      <InsecureConnectionBanner />
      <OAuthErrorBanner />
      <ReturnContextNotice search={window.location.search} />
      <SsoAutoRedirect
        passwordMode={passwordMode}
        sessionEnded={sessionEnded}
      />
      {sessionEnded ? <SessionEndedNotice reason={endReason} /> : null}

      {isRegister ? (
        <div className="space-y-1">
          <Eyebrow>{t('foundation.signIn.eyebrowSetup')}</Eyebrow>
          <Display as="h1" size="greeting">
            {t('foundation.signIn.titleSetup')}
          </Display>
          <Lede>{t('foundation.signIn.subtitleSetup')}</Lede>
        </div>
      ) : null}

      <div className="space-y-4">
        {isRegister ? (
          <>
            <div hidden={showRestore}>
              <RegisterForm
                key={setup}
                onSwitchToSignIn={() => setTab('sign-in')}
                initialSetupToken={setup ?? ''}
              />
              {offerSignIn ? (
                <Button
                  type="button"
                  variant="link"
                  size="sm"
                  className="mt-2 w-full text-muted-foreground"
                  onClick={() => setTab('sign-in')}
                >
                  {tSignIn('register.switchToSignIn')}
                </Button>
              ) : null}
              {setupStatus.data?.needs_setup ? (
                <Button
                  ref={restoreTrigger}
                  type="button"
                  variant="link"
                  size="sm"
                  className="mt-2 w-full text-muted-foreground"
                  onClick={() => {
                    setRestoreOpened(true)
                    setRestoring(true)
                  }}
                >
                  {t('foundation.signIn.restoreLostServer')}
                </Button>
              ) : null}
            </div>
            {restoreOpened ? (
              <div hidden={!showRestore}>
                <Suspense fallback={<LoginPending />}>
                  <RestorePreflight
                    key={setup}
                    active={showRestore}
                    initialSetupToken={setup ?? ''}
                    onBack={() => {
                      returnFocus.current = true
                      setRestoring(false)
                    }}
                  />
                </Suspense>
              </div>
            ) : null}
          </>
        ) : (
          <div className="space-y-3">
            {signInContent}
            {offerSetup ? (
              <Button
                type="button"
                variant="link"
                size="sm"
                className="w-full text-muted-foreground"
                onClick={() => setTab('register')}
              >
                {t('foundation.signIn.tabSetup')}
              </Button>
            ) : null}
          </div>
        )}
        {isRegister ? <OAuthButtons /> : null}
        <Suspense fallback={null}>
          <DemoLoginEntry />
        </Suspense>
      </div>

      {devMode.data?.enabled ? (
        <div className="flex flex-wrap items-center justify-center gap-1">
          <Button
            type="button"
            variant="ghost"
            size="xs"
            className="text-muted-foreground max-sm:h-8"
            disabled={quickLogin.isPending || quickWait.isRateLimited}
            onClick={() => {
              quickLogin.mutate(
                {
                  username: DEV_MODE_USERNAME,
                  password: DEV_MODE_PASSWORD,
                },
                {
                  onSuccess: (result) => {
                    if (isApprovalRequired(result)) {
                      setQuickApproval(result)
                    }
                  },
                  onError: (error) => {
                    if (error instanceof RateLimitError) {
                      quickWait.start(error.retryAfterSeconds)
                    }
                  },
                },
              )
            }}
          >
            <FlaskConicalGlassIcon size="1.4em" />
            {quickLogin.isPending ? 'Signing in...' : 'Quick dev login'}
          </Button>
          {quickWait.isRateLimited ? (
            <RateLimitAlert {...quickWait} />
          ) : quickLogin.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{quickLogin.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <Button
            type="button"
            variant="ghost"
            size="xs"
            className="text-muted-foreground max-sm:h-8"
            onClick={() => {
              setUsername(DEV_MODE_USERNAME)
            }}
          >
            Fill username only
          </Button>
        </div>
      ) : null}
    </>
  )
  return firstRun ? (
    <Suspense fallback={<LoginPending />}>
      <FirstAdminStage>{screen}</FirstAdminStage>
    </Suspense>
  ) : (
    <LoginShell>{screen}</LoginShell>
  )
}

function LoginPending() {
  return (
    <div className="flex min-h-48 flex-col items-center justify-center gap-6">
      <LevelrailLoader size="page" />
      <SlowLoadHint />
    </div>
  )
}
