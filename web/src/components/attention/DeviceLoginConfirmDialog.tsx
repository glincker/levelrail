import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { PlatformMark } from '../PlatformMark'
import { usePlatformText } from '../usePlatformText'
import { platformFromUserAgent } from '../../lib/clientPlatform'
import { toast } from '@/components/ui/toast'
import {
  msUntilExpiry,
  formatCountdown,
  requesterLabel,
} from '../../lib/deviceLogin'
import {
  useApproveDeviceAuthRequest,
  type DeviceAccess,
  type DeviceAuthRequest,
} from '../../queries/deviceAuth'
import { useNow } from '../../hooks/useNow'
import { useInstanceInfo } from '../../queries/instance'

const ACCESS_ABILITIES: Record<DeviceAccess, string[]> = {
  deploy: ['read', 'deploy'],
  read: ['read'],
}

// Mirrors the server's narrowing: a profile only takes abilities away.
function grantedWith(abilities: string[], access: DeviceAccess | ''): string[] {
  if (!access) return abilities
  return abilities.filter((a) => ACCESS_ABILITIES[access].includes(a))
}

// Approval is never one click: the operator sees the code large and must
// confirm it matches the terminal before anything is granted.
export function DeviceLoginConfirmDialog({
  request,
  open,
  onOpenChange,
}: {
  request: DeviceAuthRequest
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('attention', { useSuspense: false })
  const approve = useApproveDeviceAuthRequest()
  const [access, setAccess] = useState<DeviceAccess | ''>('')
  const accessId = useId()
  const granted = grantedWith(request.abilities ?? [], access)
  const now = useNow()
  const { data: server } = useInstanceInfo()
  const remaining = msUntilExpiry(request, now)
  const expired = remaining <= 0
  const name = requesterLabel(request) || t('deviceLogin.unknownDevice')
  const platformText = usePlatformText()
  const platform = platformFromUserAgent(request.user_agent)

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      logo={<PlatformMark os={platform.os} className="size-8" />}
      title={t('deviceLogin.confirmTitle')}
      subtitle={t('deviceLogin.confirmBody')}
      footer={
        <>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              onOpenChange(false)
            }}
          >
            {t('deviceLogin.cancel')}
          </Button>
          <Button
            type="button"
            disabled={
              expired || approve.isPending || (!!access && !granted.length)
            }
            onClick={() => {
              const input = access
                ? { userCode: request.user_code, profile: access }
                : request.user_code
              approve.mutate(input, {
                onSuccess: () => {
                  toast.add({
                    title: t('deviceLogin.approved', { name }),
                    type: 'success',
                  })
                  onOpenChange(false)
                },
                onError: (error) => {
                  toast.add({ title: error.message, type: 'error' })
                },
              })
            }}
          >
            {t('deviceLogin.confirmApprove')}
          </Button>
        </>
      }
    >
      <div className="space-y-3">
        <p className="text-center text-sm font-medium">
          {platformText(platform)}
        </p>
        <div className="rounded-lg border border-border bg-muted/50 p-4 text-center">
          <p className="text-xs text-muted-foreground">
            {t('deviceLogin.codeLabel')}
          </p>
          <p
            className="font-mono text-4xl font-semibold tracking-widest"
            data-testid="device-confirm-code"
          >
            {request.user_code}
          </p>
          <p className="mt-2 text-xs text-muted-foreground">
            {t('deviceLogin.device', { name })}
            {request.requester_ip
              ? `, ${t('deviceLogin.from', { ip: request.requester_ip })}`
              : ''}
          </p>
          <p className="text-xs text-muted-foreground">
            {expired
              ? t('deviceLogin.expired')
              : t('deviceLogin.expiresIn', {
                  time: formatCountdown(remaining),
                })}
          </p>
        </div>
        <dl className="grid gap-x-3 gap-y-1 text-xs sm:grid-cols-[auto_1fr]">
          <dt className="text-muted-foreground">
            {t('deviceLogin.serverLabel')}
          </dt>
          <dd data-testid="device-confirm-server">
            {server ? server.name : '-'}
          </dd>
          <dt className="text-muted-foreground">
            {t('deviceLogin.fingerprintLabel')}
          </dt>
          <dd
            className="font-mono break-all"
            data-testid="device-confirm-fingerprint"
          >
            {server ? server.fingerprint : '-'}
          </dd>
          {/* Root cannot be combined, so a root request is not lowered. */}
          {request.abilities?.includes('root') ? null : (
            <>
              <dt className="text-muted-foreground">
                <label htmlFor={accessId}>{t('deviceLogin.accessLabel')}</label>
              </dt>
              <dd>
                <NativeSelect
                  id={accessId}
                  value={access}
                  onChange={(e) => {
                    setAccess(e.target.value as DeviceAccess | '')
                  }}
                >
                  <option value="">{t('deviceLogin.accessAsked')}</option>
                  <option value="deploy">
                    {t('deviceLogin.accessDeploy')}
                  </option>
                  <option value="read">{t('deviceLogin.accessRead')}</option>
                </NativeSelect>
              </dd>
            </>
          )}
          <dt className="text-muted-foreground">
            {t('deviceLogin.abilitiesLabel')}
          </dt>
          <dd>{granted.join(', ') || '-'}</dd>
        </dl>
        <p className="text-xs text-muted-foreground">
          {t('deviceLogin.fingerprintHint')}
        </p>
        {request.ip_mismatch ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>
              {t('deviceLogin.ipMismatch', { ip: request.requester_ip })}
            </AlertDescription>
          </Alert>
        ) : null}
        <p className="text-xs text-muted-foreground">
          {t('deviceLogin.agentHint')}
        </p>
      </div>
    </ModalShell>
  )
}
