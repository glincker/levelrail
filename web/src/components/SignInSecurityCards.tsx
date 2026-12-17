import { EmptyState } from '@/components/ui/empty-state'
import {
  FingerprintPatternGlassIcon,
  LockOpenGlassIcon,
  MonitorGlassIcon,
} from '@thesvg/ui-react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { SettingsSection } from './settingsKit/SettingsSection'
import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { SettingRow, SettingRows } from '@/components/ui/setting-row'
import { toast } from '@/components/ui/toast'
import {
  codeLoginSettingsQueryOptions,
  signInRequestsQueryOptions,
  trustedDevicesQueryOptions,
  useRevokeTrustedDevice,
  useUpdateCodeLoginSettings,
} from '../queries/signIn'
import { useIsRoot } from '../hooks/useIsRoot'
import { SignInRequestsList } from './attention/SignInRequestsList'
import { formatDateTime } from '@/lib/formatDate'

// Settings > Security: waiting sign-ins, trusted browsers and the
// auth.code_login setting.
export function SignInSecurityCards() {
  return (
    <>
      <SignInRequestsCard />
      <TrustedDevicesCard />
      <CodeLoginSettingsCard />
    </>
  )
}

function SignInRequestsCard() {
  const { t } = useTranslation('signIn')
  const { data } = useQuery(signInRequestsQueryOptions())
  const waiting = (data?.codes.length ?? 0) + (data?.approvals.length ?? 0)
  return (
    <SettingsSection
      id="sign-in-requests"
      icon={<LockOpenGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('requests.bannerTitle')}
      description={t('requests.warning')}
      summary={t('requests.summary', { count: waiting })}
      attention={
        waiting > 0
          ? { label: t('requests.summary', { count: waiting }) }
          : undefined
      }
      keywords={t('requests.keywords')}
    >
      <SignInRequestsList
        codes={data?.codes ?? []}
        approvals={data?.approvals ?? []}
      />
    </SettingsSection>
  )
}

function TrustedDevicesCard() {
  const { t } = useTranslation('signIn')
  const { data } = useQuery(trustedDevicesQueryOptions())
  const revoke = useRevokeTrustedDevice()
  const devices = data ?? []
  return (
    <SettingsSection
      id="trusted-devices"
      icon={<MonitorGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('devices.title')}
      description={t('devices.description')}
      summary={t('devices.summary', { count: devices.length })}
      keywords={t('devices.keywords')}
    >
      <>
        {devices.length === 0 ? (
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
                  variant="outline"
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
    </SettingsSection>
  )
}

function CodeLoginSettingsCard() {
  const { t } = useTranslation('signIn')
  const isRoot = useIsRoot()
  const { data } = useQuery(codeLoginSettingsQueryOptions())
  const update = useUpdateCodeLoginSettings()
  if (!data) {
    return null
  }
  const save = (body: { admins?: boolean; others?: boolean }) => {
    update.mutate(body, {
      onSuccess: () =>
        toast.add({ title: t('settings.saved'), type: 'success' }),
      onError: (e) =>
        toast.add({
          title: e.message || t('settings.saveFailed'),
          type: 'error',
        }),
    })
  }
  return (
    <SettingsSection
      id="code-login"
      icon={<FingerprintPatternGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('settings.title')}
      description={t('settings.description')}
      summary={
        data.new_device_approval
          ? t('settings.approvalOn')
          : t('settings.approvalOff')
      }
      keywords={t('settings.keywords')}
    >
      <SettingRows>
        <SettingRow
          title={t('settings.admins')}
          description={t('settings.adminsHint')}
        >
          <Switch
            checked={data.admins}
            disabled={!isRoot || update.isPending}
            aria-label={t('settings.admins')}
            onCheckedChange={(next) => save({ admins: next })}
          />
        </SettingRow>
        <SettingRow title={t('settings.others')}>
          <Switch
            checked={data.others}
            disabled={!isRoot || update.isPending}
            aria-label={t('settings.others')}
            onCheckedChange={(next) => save({ others: next })}
          />
        </SettingRow>
        <SettingRow
          title={t('settings.approvalTitle')}
          description={
            data.new_device_approval
              ? t('settings.approvalOn')
              : t('settings.approvalOff')
          }
        >
          <span className="text-sm text-muted-foreground">
            {data.new_device_approval
              ? t('settings.approvalStateOn')
              : t('settings.approvalStateOff')}
          </span>
        </SettingRow>
      </SettingRows>
    </SettingsSection>
  )
}
