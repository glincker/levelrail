import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { FlaskConicalGlassIcon, LogOutGlassIcon } from '@thesvg/ui-react'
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
import { Alert, AlertDescription } from './ui/alert'
import { PageSpinner } from './ui/page-spinner'
import { RegisterForm } from './RegisterForm'
import { OAuthButtons } from './OAuthButtons'
import { OAuthErrorBanner } from './OAuthErrorBanner'
import { SsoAutoRedirect } from './SsoAutoRedirect'
import { SignInFlow } from './SignInFlow'
import { SessionLinkPanel } from './SessionLinkPanel'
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

  const signInContent = (
    <SignInFlow
      key={quickApproval?.approval_id ?? 'flow'}
      initialApproval={quickApproval ?? undefined}
      username={username}
      onUsernameChange={setUsername}
      resumeApprovalId={resumeApprovalId}
      providers={<OAuthButtons />}
    />
  )

  if (sessionLink || loginLink) {
    return (
      <LoginShell>
        {loginLink ? (
          <Suspense fallback={<PageSpinner />}>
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
      <SsoAutoRedirect
        passwordMode={passwordMode}
        sessionEnded={sessionEnded}
      />
      {sessionEnded ? (
        <Alert role="status">
          <LogOutGlassIcon size="1.4em" />
          <AlertDescription>{t('sessionEnded.notice')}</AlertDescription>
        </Alert>
      ) : null}

      <div className="space-y-1">
        {isRegister ? (
          <Eyebrow>{t('foundation.signIn.eyebrowSetup')}</Eyebrow>
        ) : null}
        <Display as="h1" size="greeting">
          {isRegister
            ? t('foundation.signIn.titleSetup')
            : t('foundation.signIn.titleSignIn')}
        </Display>
        <Lede>
          {isRegister
            ? t('foundation.signIn.subtitleSetup')
            : t('foundation.signIn.subtitleSignIn')}
        </Lede>
      </div>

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
                <Suspense fallback={<PageSpinner />}>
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
        <div className="space-y-2 rounded-lg border border-border/60 p-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="w-full max-sm:h-10"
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
            {quickLogin.isPending
              ? 'Signing in...'
              : `Quick dev login (${DEV_MODE_USERNAME}/${DEV_MODE_PASSWORD})`}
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
            size="sm"
            className="w-full text-muted-foreground max-sm:h-10"
            onClick={() => {
              setUsername(DEV_MODE_USERNAME)
            }}
          >
            Fill username only (test the sign-in flow above)
          </Button>
        </div>
      ) : null}
    </>
  )
  return firstRun ? (
    <Suspense fallback={<PageSpinner />}>
      <FirstAdminStage>{screen}</FirstAdminStage>
    </Suspense>
  ) : (
    <LoginShell>{screen}</LoginShell>
  )
}
