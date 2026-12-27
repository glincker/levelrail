import { Suspense, lazy, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { toast } from '@/components/ui/toast'
import {
  formatCountdown,
  liveDeviceRequests,
  msUntilExpiry,
  requesterLabel,
} from '../../lib/deviceLogin'
import {
  useDenyDeviceAuthRequest,
  useLiveDeviceAuthRequests,
  type DeviceAuthRequest,
} from '../../queries/deviceAuth'
import { ResolvedLoginStrips } from './ResolvedLoginStrips'
import { useNow } from '../../hooks/useNow'

// Deferred until the first Confirm click; kept mounted afterwards so closing animates.
const DeviceLoginConfirmDialog = lazy(() =>
  import('./DeviceLoginConfirmDialog').then((m) => ({
    default: m.DeviceLoginConfirmDialog,
  })),
)

// Shown on every page while a CLI login waits, one notice per login. There is
// deliberately no dismiss button: it disappears only when the request is
// approved, denied or expires, so an operator cannot lose track of it. Logins
// that then expired or were denied stay as dismissable information.
export function DeviceLoginBanner() {
  const { data } = useLiveDeviceAuthRequests()
  const now = useNow()
  return (
    <>
      {liveDeviceRequests(data, now).map((r) => (
        <DeviceLoginNotice key={r.user_code} request={r} now={now} />
      ))}
      <ResolvedLoginStrips />
    </>
  )
}

function DeviceLoginNotice({
  request,
  now,
}: {
  request: DeviceAuthRequest
  now: number
}) {
  const { t } = useTranslation('attention', { useSuspense: false })
  const [confirming, setConfirming] = useState(false)
  const [confirmMounted, setConfirmMounted] = useState(false)
  const deny = useDenyDeviceAuthRequest()
  const name = requesterLabel(request) || t('deviceLogin.unknownDevice')

  return (
    <>
      <ShellNotice
        kind="deviceLogin"
        instance={request.user_code}
        tone={request.ip_mismatch ? 'danger' : 'info'}
        icon={
          request.ip_mismatch ? (
            <TriangleAlertGlassIcon />
          ) : (
            <TerminalGlassIcon />
          )
        }
        text={`${t('deviceLogin.bannerTitle')}: ${name}`}
        extra={
          <span
            className="font-mono text-base font-semibold tracking-widest max-sm:text-sm max-sm:tracking-wide"
            data-testid="device-banner-code"
          >
            {request.user_code}
          </span>
        }
        action={
          <Button
            type="button"
            size="sm"
            className="shrink-0"
            onClick={() => {
              setConfirmMounted(true)
              setConfirming(true)
            }}
          >
            {t('deviceLogin.review')}
          </Button>
        }
        details={
          <>
            <p>
              {t('deviceLogin.device', { name })}
              {request.requester_ip
                ? `, ${t('deviceLogin.from', { ip: request.requester_ip })}`
                : ''}
              {', '}
              {t('deviceLogin.expiresIn', {
                time: formatCountdown(msUntilExpiry(request, now)),
              })}
            </p>
            {request.ip_mismatch ? (
              <p className="font-medium text-destructive">
                {t('deviceLogin.ipMismatch', { ip: request.requester_ip })}
              </p>
            ) : null}
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={deny.isPending}
                onClick={() => {
                  deny.mutate(request.user_code, {
                    onSuccess: () => {
                      toast.add({
                        title: t('deviceLogin.denied', { name }),
                        type: 'success',
                      })
                    },
                    onError: (error) => {
                      toast.add({ title: error.message, type: 'error' })
                    },
                  })
                }}
              >
                {t('deviceLogin.deny')}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                render={<Link to="/settings/cli-access" />}
              >
                {t('items.openCliAccess')}
              </Button>
            </div>
          </>
        }
      />
      {confirmMounted ? (
        <Suspense fallback={null}>
          <DeviceLoginConfirmDialog
            request={request}
            open={confirming}
            onOpenChange={setConfirming}
          />
        </Suspense>
      ) : null}
    </>
  )
}
