import { useState } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ExpiredCliCodeNotice } from './ExpiredCliCodeNotice'
import { DeviceLoginConfirmDialog } from './attention/DeviceLoginConfirmDialog'
import { PlatformLine } from './PlatformMark'
import { platformFromUserAgent } from '../lib/clientPlatform'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { toast } from '@/components/ui/toast'
import {
  useApproveDeviceAuthRequest,
  useDenyDeviceAuthRequest,
} from '../queries/deviceAuth'
import type { DeviceAuthRequest } from '../queries/deviceAuth'

function formatRequestedAgo(iso: string, t: TFunction<'attention'>): string {
  const diffSec = Math.max(
    0,
    Math.round((Date.now() - new Date(iso).getTime()) / 1000),
  )
  if (diffSec < 5) return t('deviceTable.justNow')
  if (diffSec < 60) return t('deviceTable.secondsAgo', { n: diffSec })
  const diffMin = Math.round(diffSec / 60)
  if (diffMin < 60) return t('deviceTable.minutesAgo', { n: diffMin })
  return t('deviceTable.hoursAgo', { n: Math.round(diffMin / 60) })
}

function formatExpiresIn(iso: string, t: TFunction<'attention'>): string {
  const diffSec = Math.round((new Date(iso).getTime() - Date.now()) / 1000)
  if (diffSec <= 0) return t('deviceTable.expiring')
  if (diffSec < 60) return t('deviceTable.seconds', { n: diffSec })
  return t('deviceTable.minutes', { n: Math.round(diffSec / 60) })
}

// One row per pending code, split out of the route so the route stays a
// thin loader + layout shell, the same split TokenTable/UserTable use.
// A request drops off GET /api/v1/auth/device/requests the moment it's
// decided (device_auth.go's own ListPendingDeviceAuthRequests filters
// server-side), so approve/deny only need to invalidate the list query,
// never remove the row optimistically themselves.
export function DeviceAuthRequestTable({
  requests,
  highlightUserCode,
}: {
  requests: DeviceAuthRequest[]
  highlightUserCode?: string
}) {
  const { t } = useTranslation('attention')
  const approve = useApproveDeviceAuthRequest()
  const deny = useDenyDeviceAuthRequest()
  const [confirming, setConfirming] = useState<DeviceAuthRequest | null>(null)

  const notice = highlightUserCode ? (
    <ExpiredCliCodeNotice code={highlightUserCode} />
  ) : null

  if (requests.length === 0) {
    return (
      <>
        {notice}
        <EmptyState
          compact
          icon={<TerminalGlassIcon className="size-5" />}
          title={t('deviceLogin.emptyTitle')}
          description={t('deviceLogin.emptyBody')}
        />
      </>
    )
  }

  const columns: ResponsiveColumn<DeviceAuthRequest>[] = [
    {
      id: 'code',
      primary: true,
      header: t('deviceTable.code'),
      cell: (request) => (
        <span className="font-mono font-medium text-foreground">
          {request.user_code}
        </span>
      ),
    },
    {
      id: 'device',
      header: t('deviceTable.device'),
      cell: (request) => (
        <div className="space-y-0.5">
          {request.client_name ? (
            <span className="block">{request.client_name}</span>
          ) : (
            <span className="block text-muted-foreground">
              {t('deviceTable.unknownDevice')}
            </span>
          )}
          <PlatformLine
            platform={platformFromUserAgent(request.user_agent)}
            className="text-xs text-muted-foreground"
          />
        </div>
      ),
    },
    {
      id: 'from',
      header: t('deviceTable.from'),
      priority: 2,
      cell: (request) => (
        <span className="text-muted-foreground">
          <span className="font-mono text-xs">
            {request.requester_ip || '-'}
          </span>
          {request.ip_mismatch ? (
            <span
              className="ml-1.5 inline-flex items-center gap-1 text-xs font-medium text-destructive"
              title={t('deviceLogin.ipMismatch', { ip: request.requester_ip })}
            >
              <TriangleAlertGlassIcon
                aria-hidden="true"
                className="size-6 text-tone-warning"
              />
              {t('deviceLogin.review')}
            </span>
          ) : null}
        </span>
      ),
    },
    {
      id: 'requested',
      header: t('deviceTable.requested'),
      priority: 3,
      cell: (request) => (
        <span className="text-muted-foreground">
          {formatRequestedAgo(request.created_at, t)}
        </span>
      ),
    },
    {
      id: 'expires',
      header: t('deviceTable.expires'),
      priority: 2,
      cell: (request) => (
        <Badge variant="muted">{formatExpiresIn(request.expires_at, t)}</Badge>
      ),
    },
  ]

  return (
    <>
      {notice}
      <ResponsiveTable
        rows={requests}
        columns={columns}
        getRowId={(request) => request.user_code}
        ariaLabel={t('deviceLogin.tableLabel')}
        getRowProps={(request) => ({
          className:
            highlightUserCode === request.user_code
              ? 'bg-primary/5'
              : undefined,
        })}
        renderActions={(request) => {
          const isDeciding =
            (approve.isPending && approve.variables === request.user_code) ||
            (deny.isPending && deny.variables === request.user_code)
          return (
            <div className="flex flex-wrap items-center justify-end gap-2">
              <Button
                type="button"
                variant="destructive"
                size="sm"
                disabled={isDeciding}
                onClick={() => {
                  deny.mutate(request.user_code, {
                    onSuccess: () => {
                      toast.add({
                        title: t('deviceTable.denied', {
                          name:
                            request.client_name ||
                            t('deviceTable.unknownDevice'),
                        }),
                        type: 'success',
                      })
                    },
                    onError: (error) => {
                      toast.add({ title: error.message, type: 'error' })
                    },
                  })
                }}
              >
                {t('deviceTable.deny')}
              </Button>
              <Button
                type="button"
                variant="default"
                size="sm"
                disabled={isDeciding}
                onClick={() => {
                  setConfirming(request)
                }}
              >
                {t('deviceLogin.review')}
              </Button>
            </div>
          )
        }}
      />
      {confirming ? (
        <DeviceLoginConfirmDialog
          request={confirming}
          open
          onOpenChange={(next) => {
            if (!next) {
              setConfirming(null)
            }
          }}
        />
      ) : null}
    </>
  )
}
