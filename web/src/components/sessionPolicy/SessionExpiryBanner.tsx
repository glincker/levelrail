import { useCallback, useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ClockGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { useLogout } from '@/queries/auth'
import {
  sessionStatusQueryOptions,
  timeLeft,
  useExtendSession,
  type SessionStatus,
} from '@/queries/sessionStatus'

const TICK_MS = 1000

function clock(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, '0')}`
}

function Warning({
  status,
  left,
  refresh,
}: {
  status: SessionStatus
  /** Milliseconds left when the status was read, by the server's clock. */
  left: number
  refresh: () => void
}) {
  const { t, i18n } = useTranslation('sso', { useSuspense: false })
  const extend = useExtendSession()
  const logout = useLogout()
  const [shown, setShown] = useState(left)

  useEffect(() => {
    const start = performance.now()
    const id = window.setInterval(() => {
      const next = left - (performance.now() - start)
      setShown(next)
      if (next <= 0) {
        window.clearInterval(id)
        refresh()
      }
    }, TICK_MS)
    return () => window.clearInterval(id)
  }, [left, refresh])

  const at = new Intl.DateTimeFormat(i18n.language, {
    timeStyle: 'short',
  }).format(new Date(status.ends_at))
  return (
    <ShellNotice
      kind="sessionExpiry"
      tone="warning"
      icon={<ClockGlassIcon />}
      text={t(
        status.can_extend ? 'policy.expiry.idle' : 'policy.expiry.final',
        {
          at,
        },
      )}
      extra={
        <>
          <span aria-hidden="true" className="font-medium tabular-nums">
            {clock(shown)}
          </span>
          {extend.error ? (
            <span role="alert" className="text-tone-danger">
              {extend.error.message}
            </span>
          ) : null}
        </>
      }
      action={
        status.can_extend ? (
          <Button
            size="sm"
            className="shrink-0"
            disabled={extend.isPending}
            onClick={() => extend.mutate()}
          >
            {t('policy.expiry.stay')}
          </Button>
        ) : (
          <Button
            size="sm"
            variant="outline"
            className="shrink-0"
            disabled={logout.isPending}
            onClick={() => logout.mutate()}
          >
            {t('policy.expiry.again')}
          </Button>
        )
      }
    />
  )
}

/** Warns shortly before the session ends. Only an idle limit can be pushed back, never the maximum lifetime. */
export function SessionExpiryBanner() {
  const { data, refetch } = useQuery(sessionStatusQueryOptions())
  const refresh = useCallback(() => void refetch(), [refetch])
  if (!data) return null
  const left = timeLeft(data)
  if (left <= 0 || left > data.notice_seconds * 1000) return null
  return <Warning status={data} left={left} refresh={refresh} />
}
