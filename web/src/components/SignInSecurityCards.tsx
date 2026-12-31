import { useQuery } from '@tanstack/react-query'
import { MonitorGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { EmptyState } from '@/components/ui/empty-state'
import { LoadError } from '@/components/LoadError'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import {
  trustedDevicesQueryOptions,
  useRevokeTrustedDevice,
} from '../queries/signIn'

export function TrustedDevicesList() {
  const { t } = useTranslation('signIn')
  const { data, error, refetch } = useQuery(trustedDevicesQueryOptions())
  const revoke = useRevokeTrustedDevice()
  const devices = data ?? []
  return (
    <>
      {error && !data ? (
        <LoadError error={error} onRetry={() => void refetch()} />
      ) : devices.length === 0 ? (
        <EmptyState
          kind="no-results"
          icon={<MonitorGlassIcon className="size-5" aria-hidden="true" />}
          title={t('devices.empty')}
          description={t('devices.emptyHint')}
        />
      ) : (
        <ul className="divide-y divide-border">
          {devices.map((d) => (
            <li
              key={d.id}
              className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2 text-sm"
            >
              <div className="min-w-0 flex-1">
                <p className="truncate font-medium">
                  {d.label}
                  {d.current ? (
                    <span className="ml-2 text-xs text-muted-foreground">
                      {t('devices.current')}
                    </span>
                  ) : null}
                </p>
                <p className="text-xs text-muted-foreground">
                  {t('devices.lastUsed', {
                    time: formatDateTime(new Date(d.last_used_at)),
                    ip: d.ip,
                  })}
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="secondary"
                disabled={revoke.isPending}
                onClick={() => {
                  revoke.mutate(d.id, {
                    onSuccess: () =>
                      toast.add({
                        title: t('devices.revoked'),
                        type: 'success',
                      }),
                    onError: (e) =>
                      toast.add({
                        title: e.message || t('devices.revokeFailed'),
                        type: 'error',
                      }),
                  })
                }}
              >
                {t('devices.revoke')}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
