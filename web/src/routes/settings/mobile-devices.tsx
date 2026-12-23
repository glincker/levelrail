import { copyText } from '@/lib/clipboard'
import { useCallback, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  EllipsisGlassIcon,
  TrashGlassIcon,
  QrCodeGlassIcon,
  SmartphoneGlassIcon,
} from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { DataListRow } from '@/components/ui/data-list-row'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import { Badge } from '@/components/ui/badge'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { StepUpDialog } from '../../components/env/StepUpDialog'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { requireExperimental } from '../../lib/experimental'
import {
  createMobilePairingCode,
  MOBILE_PAIRING_STEP_UP_APP,
  mobileDevicesQueryOptions,
  useMobileDevices,
  useRevokeMobileDevice,
  type MobileDevice,
  type MobilePairingCode,
} from '../../queries/mobileDevices'
import { formatDateTime } from '@/lib/formatDate'
import { PlatformMark } from '../../components/PlatformMark'
import { usePlatformText } from '../../components/usePlatformText'
import { platformFromParts } from '../../lib/clientPlatform'

export const Route = createFileRoute('/settings/mobile-devices')({
  beforeLoad: ({ context: { queryClient }, location }) =>
    requireExperimental(queryClient, 'mobile-api', location.href),
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(mobileDevicesQueryOptions()),
  component: MobileDevicesPage,
  pendingComponent: () => <TableSkeleton columnCount={6} rowCount={3} />,
})

function CopyRow({ value, label }: { value: string; label: string }) {
  const { t } = useTranslation('settings')
  const [copied, setCopied] = useState(false)
  return (
    <div className="space-y-1">
      <p className="text-xs text-muted-foreground">{label}</p>
      <div className="flex items-center gap-2 rounded-lg bg-muted/50 p-2">
        <code className="min-w-0 flex-1 text-xs break-all">{value}</code>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            void copyText(value, () => {
              setCopied(true)
              setTimeout(() => setCopied(false), 2000)
            })
          }}
        >
          {copied ? (
            <CheckGlassIcon size="1.4em" aria-hidden="true" />
          ) : (
            <CopyGlassIcon size="1.4em" aria-hidden="true" />
          )}
          {copied ? t('mobileDevices.copied') : t('mobileDevices.copy')}
        </Button>
      </div>
    </div>
  )
}

function formatTime(value?: string): string {
  return value ? formatDateTime(new Date(value)) : ''
}

function MobileDevicesPage() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const { data: devices = [], isLoading } = useMobileDevices()
  const revoke = useRevokeMobileDevice()
  const platformText = usePlatformText()
  const [pairing, setPairing] = useState<MobilePairingCode | null>(null)
  const [target, setTarget] = useState<MobileDevice | null>(null)
  const onError = useCallback(
    (error: unknown) => {
      toast.add({
        type: 'error',
        title: t('mobileDevices.pairFailed'),
        description: error instanceof Error ? error.message : undefined,
      })
    },
    [t],
  )
  const gate = useStepUpGate(onError)

  const startPairing = () => {
    void gate.guard(
      { action: 'manage', app: MOBILE_PAIRING_STEP_UP_APP },
      async () => {
        setPairing(await createMobilePairingCode())
      },
    )
  }

  return (
    <PageTemplate
      icon={<SmartphoneGlassIcon size="1.4em" />}
      title={t('mobileDevices.title')}
      description={t('mobileDevices.description')}
      actions={
        <Button type="button" onClick={startPairing}>
          <QrCodeGlassIcon size="1.4em" aria-hidden="true" />
          {t('mobileDevices.pair')}
        </Button>
      }
    >
      <SettingsPage pageKey="settings-mobile-devices">
        <div className="space-y-3">
          <SettingsPageIndex
            label={t('mobileDevicesPage.sections.index', {
              ns: 'settingsSections',
            })}
          />
          <SettingsSectionList>
            {pairing ? (
              <SettingsSection
                id="pairing"
                icon={<QrCodeGlassIcon size="1.4em" aria-hidden="true" />}
                title={t('mobileDevices.pairingTitle')}
                description={t('mobileDevices.pairingHint', {
                  time: formatTime(pairing.expires_at),
                })}
                summary={t('mobileDevicesPage.sections.pairingSummary', {
                  ns: 'settingsSections',
                  time: formatTime(pairing.expires_at),
                })}
                modified
                persistentActions
                actions={
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setPairing(null)}
                  >
                    {t('mobileDevices.done')}
                  </Button>
                }
                keywords={t('mobileDevicesPage.sections.pairingKeywords', {
                  ns: 'settingsSections',
                })}
              >
                <div className="space-y-3 p-4">
                  <CopyRow
                    value={pairing.code}
                    label={t('mobileDevices.codeLabel')}
                  />
                  <CopyRow
                    value={pairing.pair_url}
                    label={t('mobileDevices.linkLabel')}
                  />
                  <CopyRow
                    value={pairing.server_url}
                    label={t('mobileDevices.serverLabel')}
                  />
                </div>
              </SettingsSection>
            ) : null}
            <SettingsSection
              id="devices"
              icon={<SmartphoneGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('mobileDevices.devicesTitle')}
              summary={t('mobileDevices.devicesCount', {
                count: devices.length,
              })}
              modified={devices.length > 0}
              keywords={[
                t('mobileDevicesPage.sections.devicesKeywords', {
                  ns: 'settingsSections',
                }),
                ...devices.map((d) => d.name),
              ].join(' ')}
            >
              {isLoading ? (
                <TableSkeleton columnCount={6} rowCount={3} />
              ) : devices.length === 0 ? (
                <EmptyState
                  className="gap-2 border-0 bg-transparent py-4"
                  icon={<SmartphoneGlassIcon className="size-6" />}
                  title={t('mobileDevices.emptyTitle')}
                  description={t('mobileDevices.emptyDescription')}
                />
              ) : (
                <div className="px-4">
                  <ul
                    aria-label={t('a11y.tables.mobileDevices', {
                      ns: 'common',
                    })}
                  >
                    {devices.map((d) => (
                      <DataListRow
                        key={d.id}
                        leading={
                          <PlatformMark os={platformFromParts(d.platform).os} />
                        }
                        title={d.name}
                        subtitle={[
                          platformText(platformFromParts(d.platform)),
                          `${t('mobileDevices.colLastSeen')}: ${
                            d.last_seen_at
                              ? formatTime(d.last_seen_at)
                              : t('mobileDevices.never')
                          }`,
                          `${t('mobileDevices.colCreated')}: ${formatTime(d.created_at)}`,
                        ].join(' · ')}
                        status={
                          d.expired ? (
                            <Badge variant="destructive">
                              {t('mobileDevices.expired')}
                            </Badge>
                          ) : (
                            <Badge variant="muted">
                              {t('mobileDevices.colExpires')}{' '}
                              {formatTime(d.expires_at)}
                            </Badge>
                          )
                        }
                        menu={
                          <DropdownMenu>
                            <DropdownMenuTrigger
                              render={
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="icon-sm"
                                  aria-label={t('mobileDevices.rowActions', {
                                    name: d.name,
                                  })}
                                />
                              }
                            >
                              <EllipsisGlassIcon size="1.4em" />
                            </DropdownMenuTrigger>
                            <DropdownMenuContent align="end">
                              <DropdownMenuItem
                                className="text-destructive"
                                onClick={() => setTarget(d)}
                              >
                                <TrashGlassIcon size="1.4em" />
                                {t('mobileDevices.revoke')}
                              </DropdownMenuItem>
                            </DropdownMenuContent>
                          </DropdownMenu>
                        }
                      />
                    ))}
                  </ul>
                </div>
              )}
            </SettingsSection>
          </SettingsSectionList>
        </div>
      </SettingsPage>
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) setTarget(null)
        }}
        title={t('mobileDevices.revokeTitle', { name: target?.name ?? '' })}
        description={t('mobileDevices.revokeDescription')}
        confirmLabel={t('mobileDevices.revoke')}
        tone="destructive"
        pending={revoke.isPending}
        error={revoke.error?.message ?? null}
        onConfirm={() => {
          if (!target) return
          revoke.mutate(target.id, {
            onSuccess: () => {
              toast.add({
                type: 'success',
                title: t('mobileDevices.revoked', { name: target.name }),
              })
              setTarget(null)
            },
          })
        }}
      />
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </PageTemplate>
  )
}
