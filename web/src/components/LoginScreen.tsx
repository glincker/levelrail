import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { FlaskConicalGlassIcon, LogOutGlassIcon } from '@thesvg/ui-react'
import { devModeQueryOptions } from '../queries/devMode'
import { useBrand } from '../hooks/useBrand'
import { useHasStockWordmark } from '../hooks/useHasStockWordmark'
import {
  setupStatusQueryOptions,
  useLogin,
  isApprovalRequired,
  type ApprovalRequiredResponse,
} from '../queries/auth'
import { getLastUsername } from '../lib/authStore'
import { Card, CardContent } from './ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from './ui/tabs'
import { Button } from './ui/button'
import { Alert, AlertDescription } from './ui/alert'
import { PageSpinner } from './ui/page-spinner'
import { DemoLoginEntry } from './demo/DemoLoginEntry'
import { RegisterForm } from './RegisterForm'
import { OAuthButtons } from './OAuthButtons'
import { OAuthErrorBanner } from './OAuthErrorBanner'
import { SsoAutoRedirect } from './SsoAutoRedirect'
import { SignInFlow } from './SignInFlow'
import { SessionLinkPanel } from './SessionLinkPanel'
import { LoginLinkPanel } from './LoginLinkPanel'
import { InsecureConnectionBanner } from './InsecureConnectionBanner'
import { ThemeToggle } from './ThemeToggle'
import { HeaderLanguageSelect } from './language/HeaderLanguageSelect'
import { BrandMarkGlyph } from './BrandMarkGlyph'
import { BrandWordmark } from './BrandWordmark'
import { LoginBrandPanel } from './LoginBrandPanel'
import { LoginAttribution } from './LoginAttribution'
import { Display, Eyebrow, Lede } from './ui/typography'

// internal/api/devmode.go's fixed pair; release builds ignore dev mode entirely (ADR 013).
const DEV_MODE_USERNAME = 'dev'
const DEV_MODE_PASSWORD = 'dev'

const RestorePreflight = lazy(() => import('./RestorePreflight'))

type LoginTab = 'sign-in' | 'register'

// The login screen for returning operators and first run alike. The setup
// tab is picked automatically while the instance has no admin, or when the
// installer's #setup=<token> link was opened. sessionLink, when present
// (a ?session_link=<token> link from "levelrail-cli auth session-link"
// or POST /api/v1/auth/session-links), replaces the sign-in form with
// SessionLinkPanel.
export function LoginScreen({
  setup,
  sessionLink,
  onDismissSessionLink,
  loginLink,
  onDismissLoginLink,
  resumeApprovalId,
  sessionEnded = false,
  passwordMode = false,
}: {
  setup?: string
  sessionLink?: string
  onDismissSessionLink?: () => void
  loginLink?: string
  onDismissLoginLink?: () => void
  resumeApprovalId?: string
  sessionEnded?: boolean
  passwordMode?: boolean
}) {
  const brand = useBrand()
  const stockWordmark = useHasStockWordmark()
  const { t } = useTranslation('common')
  const setupStatus = useQuery(setupStatusQueryOptions())
  const [chosenTab, setTab] = useState<LoginTab | null>(
    setup ? 'register' : null,
  )
  const tab: LoginTab =
    chosenTab ?? (setupStatus.data?.needs_setup ? 'register' : 'sign-in')
  const brandLabel = brand.ShortName || brand.Name
  const isRegister = tab === 'register'
  // Offered only when known to be needed: while loading or failed it is a dead tab.
  const showRegisterTab =
    Boolean(setup) || setupStatus.data?.needs_setup === true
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
  const [quickApproval, setQuickApproval] =
    useState<ApprovalRequiredResponse | null>(null)

  function handleTabChange(value: unknown): void {
    if (value === 'sign-in' || value === 'register') {
      setTab(value)
    }
  }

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
      <div className="flex min-h-[70vh] flex-col items-center justify-center gap-6 px-4">
        <div className="flex flex-col items-center gap-2 text-center">
          {stockWordmark ? (
            <BrandWordmark width={140} height={49} />
          ) : (
            <>
              <div
                aria-hidden="true"
                className="flex size-10 items-center justify-center rounded-lg text-base font-semibold shadow-[0_0_0_4px_rgb(245_158_11_/_0.12)]"
              >
                <BrandMarkGlyph />
              </div>
              <span className="text-sm font-medium text-foreground">
                {brandLabel}
              </span>
            </>
          )}
        </div>
        <Card className="w-full max-w-sm shadow-sm">
          <CardContent className="space-y-4 pt-6">
            {loginLink ? (
              <LoginLinkPanel
                key={loginLink}
                token={loginLink}
                onDismiss={onDismissLoginLink}
              />
            ) : sessionLink ? (
              <SessionLinkPanel
                key={sessionLink}
                token={sessionLink}
                onDismiss={onDismissSessionLink}
              />
            ) : null}
          </CardContent>
        </Card>
      </div>
    )
  }

  return (
    <div className="grid min-h-dvh bg-background lg:grid-cols-[minmax(0,1fr)_minmax(0,1.15fr)]">
      <div className="relative flex min-w-0 flex-col px-6 pt-[max(1.5rem,env(safe-area-inset-top))] pb-[max(1.5rem,env(safe-area-inset-bottom))] sm:px-10">
        <header className="relative z-10 flex items-center justify-between">
          {stockWordmark ? (
            <BrandWordmark width={100} height={35} />
          ) : (
            <div className="flex items-center gap-2.5">
              <span
                aria-hidden="true"
                className="flex size-8 items-center justify-center rounded-lg"
              >
                <BrandMarkGlyph />
              </span>
              <span className="text-sm font-medium text-foreground">
                {brandLabel}
              </span>
            </div>
          )}
          <div className="flex items-center gap-2">
            <HeaderLanguageSelect />
            <ThemeToggle />
          </div>
        </header>

        <main className="relative z-10 mx-auto flex w-full max-w-sm flex-1 flex-col justify-center gap-4 py-6">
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

          <div className="space-y-2">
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
            {showRegisterTab ? (
              <Tabs value={tab} onValueChange={handleTabChange}>
                <TabsList className="grid w-full grid-cols-2">
                  <TabsTrigger value="sign-in">
                    {t('foundation.signIn.tabSignIn')}
                  </TabsTrigger>
                  <TabsTrigger value="register">
                    {t('foundation.signIn.tabSetup')}
                  </TabsTrigger>
                </TabsList>
                <TabsContent value="sign-in" className="space-y-3 pt-2">
                  {signInContent}
                </TabsContent>
                <TabsContent value="register" className="pt-2">
                  <div hidden={showRestore}>
                    <RegisterForm
                      onSwitchToSignIn={() => setTab('sign-in')}
                      initialSetupToken={setup ?? ''}
                    />
                    {setupStatus.data?.needs_setup ? (
                      <Button
                        ref={restoreTrigger}
                        type="button"
                        variant="link"
                        className="mt-2 w-full"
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
                </TabsContent>
              </Tabs>
            ) : (
              <div className="space-y-3">{signInContent}</div>
            )}
            {isRegister ? <OAuthButtons /> : null}
            <DemoLoginEntry />
          </div>

          {devMode.data?.enabled ? (
            <div className="space-y-2 rounded-lg border border-border/60 p-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="w-full max-sm:h-10"
                disabled={quickLogin.isPending}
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
                    },
                  )
                }}
              >
                <FlaskConicalGlassIcon size="1.4em" />
                {quickLogin.isPending
                  ? 'Signing in...'
                  : `Quick dev login (${DEV_MODE_USERNAME}/${DEV_MODE_PASSWORD})`}
              </Button>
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
        </main>

        <footer className="mx-auto w-full max-w-sm">
          <LoginAttribution />
        </footer>
      </div>

      <LoginBrandPanel name={brand.Name} />
    </div>
  )
}
