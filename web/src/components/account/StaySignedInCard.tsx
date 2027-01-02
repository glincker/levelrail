import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { checkSessionGone } from '../../lib/authBoot'
import { isUnauthorized } from '../../lib/apiError'
import { formatAbsolute } from '../../lib/dateFormat'
import { parseGoDuration } from '../../lib/goDuration'
import { securitySessionsQueryOptions } from '../../queries/securityCenter'
import {
  effectiveSessionPolicyQueryOptions,
  instanceSessionPolicyQueryOptions,
} from '../../queries/sessionPolicy'
import {
  sessionStatusQueryOptions,
  useRememberSession,
} from '../../queries/sessionStatus'
import { loginOptionsQueryOptions } from '../../queries/signIn'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { StepUpDialog } from '../env/StepUpDialog'
import { DAY, formatSpan } from '../sessionPolicy/policyModel'

const SCOPE = { action: 'manage', app: 'session-remember' } as const

export function StaySignedInCard() {
  const { t, i18n } = useTranslation('staySignedIn')
  const queryClient = useQueryClient()
  const status = useQuery(sessionStatusQueryOptions()).data
  const options = useQuery(loginOptionsQueryOptions()).data
  const effective = useQuery(effectiveSessionPolicyQueryOptions()).data
  const sessions = useQuery(securitySessionsQueryOptions('')).data
  const remember = useRememberSession()
  const [confirmOff, setConfirmOff] = useState(false)
  const [busy, setBusy] = useState(false)
  const gate = useStepUpGate((error) => {
    // A turn-off that ends the session is answered with a 401.
    if (isUnauthorized(error)) void checkSessionGone()
    else {
      toast.add({
        title: error instanceof Error ? error.message : String(error),
        type: 'error',
      })
    }
  })

  const days = options?.remember_days ?? 0
  // Token and link sessions have no status, so there is nothing to change.
  if (!status || (days <= 0 && !status.remembered)) return null

  const idle = parseGoDuration(effective?.idle_timeout ?? '') ?? 0
  const lifetime = parseGoDuration(effective?.max_lifetime ?? '') ?? 0
  const keptIdle = parseGoDuration(options?.remember_idle ?? '') ?? 0
  const teamIdle =
    status.remembered && idle > 0 && (keptIdle === 0 || idle < keptIdle)
  const teamLifetime =
    status.remembered && lifetime > 0 && lifetime < days * DAY
  const span = (ms: number) => formatSpan(ms, i18n.language)

  const apply = async (on: boolean) => {
    setBusy(true)
    await gate.guard(SCOPE, () => remember(on))
    setBusy(false)
  }

  const turnOff = async () => {
    const created = sessions?.sessions.find((s) => s.current)?.created_at
    setBusy(true)
    // Only admins can read the normal lifetime; anyone else is asked first.
    const policy = await queryClient
      .fetchQuery(instanceSessionPolicyQueryOptions())
      .catch(() => null)
    const normal = parseGoDuration(policy?.max_lifetime ?? '') ?? 0
    if (created && Date.now() - Date.parse(created) < normal) await apply(false)
    else {
      setBusy(false)
      setConfirmOff(true)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-2 text-sm">
        <label className="flex items-center justify-between gap-3">
          <span>{t('toggle')}</span>
          <Switch
            checked={status.remembered}
            disabled={busy}
            onCheckedChange={(next) => {
              void (next ? apply(true) : turnOff())
            }}
          />
        </label>
        <p>
          {idle > 0
            ? t('askAgainIdle', {
                date: formatAbsolute(status.expires_at),
                idle: span(idle),
              })
            : t('askAgain', { date: formatAbsolute(status.expires_at) })}
        </p>
        {teamIdle ? <p>{t('teamIdle', { idle: span(idle) })}</p> : null}
        {teamLifetime ? (
          <p>{t('teamLifetime', { time: span(lifetime) })}</p>
        ) : null}
        <p className="break-all text-muted-foreground">
          {t('host', { host: window.location.host })}
        </p>
      </CardContent>
      <ConfirmDialog
        open={confirmOff}
        onOpenChange={setConfirmOff}
        title={t('confirm.title')}
        description={t('confirm.body')}
        confirmLabel={t('confirm.action')}
        focusCancel
        onConfirm={() => {
          setConfirmOff(false)
          void apply(false)
        }}
      />
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t('stepUp')}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </Card>
  )
}

// ref: 2103ab736b12
