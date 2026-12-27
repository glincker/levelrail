import { ServerCommandDetails } from '../components/ServerCommandDetails'
import { UserGlassIcon } from '@thesvg/ui-react'
import { AuthInput } from '../components/auth/AuthInput'
import { Button } from '../components/ui/button'
import { ProviderButtons } from '../components/OAuthButtons'
import { LevelrailLoader } from '../components/ui/levelrail-loader'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ApprovalEnded,
  ApprovalPrompt,
} from '../components/NewDeviceApprovalWait'
import { LoginCodeInput } from '../components/LoginCodeInput'
import { Display } from '../components/ui/typography'

export default function AuthPreview({
  state,
}: {
  state: 'oauth' | 'motion' | 'loading' | 'qr' | 'otp' | 'expired' | 'denied'
}) {
  const { t } = useTranslation('signIn')
  const [code, setCode] = useState('')
  return (
    <>
      <nav className="flex flex-wrap gap-3 text-sm">
        {(
          [
            'oauth',
            'motion',
            'loading',
            'qr',
            'otp',
            'expired',
            'denied',
          ] as const
        ).map((item) => (
          <a
            key={item}
            className="aria-current:underline"
            aria-current={state === item ? 'page' : undefined}
            href={`?preview=${item}`}
          >
            {item === 'oauth'
              ? 'OAuth'
              : item === 'otp' || item === 'qr'
                ? item.toUpperCase()
                : item[0]?.toUpperCase() + item.slice(1)}
          </a>
        ))}
        <a className="ms-auto underline" href="/login">
          Exit preview
        </a>
      </nav>
      <p className="text-sm text-muted-foreground">
        Design preview · Sample data only. No sign-in requests are sent.
      </p>
      {state === 'oauth' ? (
        <OAuthDemo />
      ) : state === 'motion' ? (
        <MotionDemo />
      ) : state === 'loading' ? (
        <div className="flex min-h-48 items-center justify-center gap-8">
          <LevelrailLoader size="page" />
          <LevelrailLoader size="row" decorative />
          <LevelrailLoader size="inline" decorative />
        </div>
      ) : state === 'qr' ? (
        <SampleApproval />
      ) : state === 'otp' ? (
        <>
          <Display as="h1" size="greeting">
            {t('code.enterTitle')}
          </Display>
          <label htmlFor="code-login-code">{t('code.codeLabel')}</label>
          <LoginCodeInput
            value={code}
            onChange={setCode}
            invalid={false}
            pending={false}
          />
          <p id="code-login-status">
            Try pasting ABCD-1234. Use sample codes only.
          </p>
        </>
      ) : (
        <ApprovalEnded
          denied={state === 'denied'}
          onStartAgain={() => window.location.assign('?preview=qr')}
        />
      )}
    </>
  )
}

function SampleApproval() {
  const { t } = useTranslation('signIn')
  const [duration] = useState(() =>
    new URLSearchParams(window.location.search).get('fast') === '1' ? 8 : 120,
  )
  const [deadline, setDeadline] = useState(() => Date.now() + duration * 1000)
  const [now, setNow] = useState(Date.now)
  const remaining = Math.max(0, Math.ceil((deadline - now) / 1000))
  const expired = remaining === 0
  useEffect(() => {
    if (expired) return
    const id = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [expired])
  if (expired)
    return (
      <ApprovalEnded
        denied={false}
        onStartAgain={() => {
          const start = Date.now()
          setNow(start)
          setDeadline(start + duration * 1000)
        }}
      />
    )
  return (
    <>
      <ApprovalPrompt
        matchNumber={42}
        remaining={remaining}
        totalSeconds={duration}
        pending
        sample
      />
      <ServerCommandDetails command="levelrail approve-signin sample --match 42">
        <p className="text-xs text-muted-foreground">
          {t('approval.serverNote')}
        </p>
      </ServerCommandDetails>
    </>
  )
}

function MotionDemo() {
  const [state, setState] = useState<
    'idle' | 'verifying' | 'success' | 'error'
  >('idle')
  const [outcome, setOutcome] = useState<'success' | 'error'>('success')
  useEffect(() => {
    if (state !== 'verifying') return
    const timer = window.setTimeout(() => setState(outcome), 1800)
    return () => window.clearTimeout(timer)
  }, [state, outcome])
  return (
    <div data-auth-scene={state} className="space-y-5">
      <Display as="h1" size="greeting">
        {
          {
            idle: 'Sign in',
            verifying: 'Verifying…',
            success: 'Signed in',
            error: 'Try again',
          }[state]
        }
      </Display>
      <div className="flex flex-wrap gap-3">
        {(['success', 'error'] as const).map((result) => (
          <button
            type="button"
            key={result}
            disabled={state === 'verifying'}
            className="rounded-xl border border-border bg-card px-4 py-3 shadow-(--glinr-elev-1) hover:bg-muted disabled:opacity-50"
            onClick={() => {
              setOutcome(result)
              setState('verifying')
            }}
          >
            Preview {result}
          </button>
        ))}
        <button type="button" onClick={() => setState('idle')}>
          Reset
        </button>
      </div>
    </div>
  )
}

function OAuthDemo() {
  const [chosen, choose] = useState('')
  return (
    <div className="space-y-5">
      <Display as="h1" size="greeting">
        Sign in
      </Display>
      <div className="space-y-3">
        <label htmlFor="preview-user" className="text-sm font-medium">
          Username
        </label>
        <AuthInput
          id="preview-user"
          icon={UserGlassIcon}
          className="mt-2 h-12 rounded-xl"
          readOnly
          autoComplete="off"
        />
        <Button
          className="h-12 w-full rounded-xl! disabled:bg-muted disabled:text-muted-foreground disabled:opacity-100"
          disabled
        >
          Continue
        </Button>
      </div>
      <div className="flex items-center gap-3 text-xs text-muted-foreground">
        <span className="h-px flex-1 bg-border" />
        or
        <span className="h-px flex-1 bg-border" />
      </div>
      <div className="space-y-2">
        <ProviderButtons
          providers={[
            { provider: 'google', enabled: true },
            { provider: 'github', enabled: true },
            { provider: 'microsoft', enabled: true },
            { provider: 'oidc', display_name: 'Company SSO', enabled: true },
          ]}
          onPreview={choose}
        />
      </div>
      <p className="min-h-12 text-sm text-muted-foreground" role="status">
        {chosen
          ? `${chosen} selected. No redirect in preview.`
          : 'Choose a provider to test the buttons.'}
      </p>
    </div>
  )
}

// ref: d73229b60f49
