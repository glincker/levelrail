import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { NativeSelect } from '@/components/ui/native-select'
import { useSetAppLanOpen, type AppLanOpen } from '../../queries/appLanOpen'

const TICK_MS = 1000
const HOUR = 3600
const CHOICES = [900, 1800, HOUR, 4 * HOUR, 8 * HOUR, 24 * HOUR]
// Refusals with fixed wording are translated; the rest carry details only the server has.
const TRANSLATED = [
  'remote_node',
  'managed_vm',
  'not_http',
  'no_private_address',
  'already_reachable',
  'unrestricted_off',
  'firewall_unenforceable',
] as const

function Warnings({ state }: { state: AppLanOpen }) {
  const { t } = useTranslation('appOverview')
  return (
    <>
      {state.nat_reason ? (
        <p className="text-xs text-destructive">{t('status.qr.net.nat')}</p>
      ) : null}
      {state.unrestricted ? (
        <p className="text-xs font-medium text-destructive">
          {t('status.qr.net.unrestricted')}
        </p>
      ) : null}
    </>
  )
}

function durationChoices(def: number, max: number): number[] {
  const all = [...CHOICES.filter((s) => s < max), def, max]
  return [...new Set(all)].sort((a, b) => a - b)
}

function remaining(until: string, now: number): string {
  const s = Math.max(0, Math.floor((Date.parse(until) - now) / 1000))
  const mm = String(Math.floor((s % 3600) / 60)).padStart(2, '0')
  const ss = String(s % 60).padStart(2, '0')
  const h = Math.floor(s / 3600)
  return h > 0 ? `${String(h)}:${mm}:${ss}` : `${mm}:${ss}`
}

function Countdown({ until }: { until: string }) {
  const { t } = useTranslation('appOverview')
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => {
      setNow(Date.now())
    }, TICK_MS)
    return () => {
      window.clearInterval(id)
    }
  }, [])
  return (
    <p className="text-xs tabular-nums">
      {t('status.qr.net.closesIn', { time: remaining(until, now) })}
    </p>
  )
}

/** Open on my network: preview, confirm, then countdown and Close now. */
export function AppLanOpenControls({
  appName,
  state,
}: {
  appName: string
  state: AppLanOpen
}) {
  const { t } = useTranslation('appOverview')
  const change = useSetAppLanOpen(appName)
  const [confirming, setConfirming] = useState(false)
  const [picked, setPicked] = useState<number | null>(null)
  const [accepted, setAccepted] = useState(false)
  const durationId = useId()
  const seconds = Math.min(picked ?? state.default_seconds, state.max_seconds)
  const error = change.error ? (
    <p className="text-xs text-destructive" role="alert">
      {change.error.message}
    </p>
  ) : null
  if (state.active) {
    return (
      <div className="flex flex-col items-center gap-2">
        {state.ready ? null : (
          <p className="text-xs text-muted-foreground" role="status">
            {t('status.qr.net.restarting')}
          </p>
        )}
        <p className="text-xs text-muted-foreground">
          {t('status.qr.net.warning')}
        </p>
        <Warnings state={state} />
        {state.expires_at ? <Countdown until={state.expires_at} /> : null}
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={change.isPending}
          onClick={() => {
            change.mutate('close')
          }}
        >
          {t('status.qr.net.close')}
        </Button>
        {error}
      </div>
    )
  }
  if (!state.available) {
    const known = TRANSLATED.find((code) => code === state.blocked)
    const why = known ? t(`status.qr.net.blocked.${known}`) : state.reason
    return why ? (
      <p className="text-xs text-muted-foreground">
        {t('status.qr.net.refused', { reason: why })}
      </p>
    ) : null
  }
  if (!confirming) {
    return (
      <Button
        type="button"
        size="sm"
        onClick={() => {
          setConfirming(true)
        }}
      >
        {t('status.qr.net.open')}
      </Button>
    )
  }
  return (
    <div className="flex w-full flex-col items-center gap-2 rounded-lg border border-border p-3">
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-left text-xs">
        <dt className="text-muted-foreground">{t('status.qr.net.address')}</dt>
        <dd className="break-all">{state.address}</dd>
        <dt className="text-muted-foreground">{t('status.qr.net.port')}</dt>
        <dd>{state.host_port}</dd>
        <dt className="self-center text-muted-foreground">
          <label htmlFor={durationId}>{t('status.qr.net.duration')}</label>
        </dt>
        <dd>
          <NativeSelect
            id={durationId}
            value={seconds}
            onChange={(e) => {
              setPicked(Number(e.target.value))
            }}
          >
            {durationChoices(state.default_seconds, state.max_seconds).map(
              (s) => (
                <option key={s} value={s}>
                  {s % HOUR === 0
                    ? t('status.qr.net.hours', { count: s / HOUR })
                    : t('status.qr.net.minutes', {
                        count: Math.round(s / 60),
                      })}
                </option>
              ),
            )}
          </NativeSelect>
        </dd>
      </dl>
      <p className="text-xs">{t('status.qr.net.restartNote')}</p>
      <p className="text-xs text-destructive">{t('status.qr.net.warning')}</p>
      <Warnings state={state} />
      {state.unrestricted ? (
        <label className="flex items-start gap-2 text-left text-xs">
          <Checkbox
            checked={accepted}
            onCheckedChange={(v) => {
              setAccepted(v)
            }}
          />
          {t('status.qr.net.accept')}
        </label>
      ) : null}
      <div className="flex gap-2">
        <Button
          type="button"
          size="sm"
          disabled={change.isPending || (state.unrestricted && !accepted)}
          onClick={() => {
            change.mutate({ seconds, allowUnrestricted: state.unrestricted })
          }}
        >
          {t('status.qr.net.confirm')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            setAccepted(false)
            setConfirming(false)
          }}
        >
          {t('status.qr.net.cancel')}
        </Button>
      </div>
      {error}
    </div>
  )
}

// ref: 9a61f527ada0
