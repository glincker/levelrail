import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { BellRingGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
} from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useTranslation } from 'react-i18next'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useCreateAlertRule } from '../queries/alerts'
import {
  useCreateNotificationChannel,
  useNotificationChannelsOptional,
} from '../queries/notificationChannels'
import { CreateNotificationChannelDialog } from './CreateNotificationChannelDialog'
import { CHANNEL_KIND_LABEL } from './notificationChannelKind'
import type { AlertRuleKind, CreateAlertRuleRequest } from '../types/alerts'
import { labelOf } from '@/lib/labelOf'
import { NoChannelsLink } from '@/components/NoChannelsLink'

const DISMISSED_STORAGE_KEY = 'dashboard-alerting-quick-setup-dismissed'

// The platform-wide kinds (internal/alerting/rules.go's Kind enum):
// each watches every certificate/node on the whole control plane, not a
// single app, so ResourceID is only ever a display label for them (see
// rules.go's own doc comment), and the name below is all that
// distinguishes one from another in the list this creates.
const RECOMMENDED_RULES: { kind: AlertRuleKind; nameKey: string }[] = [
  { kind: 'cert_expiry', nameKey: 'certExpiry' },
  { kind: 'patch_status', nameKey: 'patchStatus' },
  { kind: 'node_disk_space', nameKey: 'nodeDisk' },
  { kind: 'node_resource_usage', nameKey: 'nodeUsage' },
  { kind: 'node_offline', nameKey: 'nodeOffline' },
  { kind: 'node_cert_expiring', nameKey: 'agentCert' },
  { kind: 'control_plane_backup_stale', nameKey: 'backupStale' },
]

// What the one-address onboarding path watches: something is down, a backup
// failed, or disk is running low.
const EMAIL_QUICK_RULES: { kind: AlertRuleKind; nameKey: string }[] = [
  { kind: 'app_unhealthy', nameKey: 'appDown' },
  { kind: 'node_offline', nameKey: 'nodeOffline' },
  { kind: 'backup_failed', nameKey: 'backupFailed' },
  { kind: 'node_disk_space', nameKey: 'nodeDiskLow' },
]

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

function readDismissed(): boolean {
  try {
    return window.localStorage.getItem(DISMISSED_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

function writeDismissed(): void {
  try {
    window.localStorage.setItem(DISMISSED_STORAGE_KEY, '1')
  } catch {
    // A blocked store just means the prompt reappears next session, never
    // a reason to break the dismiss action itself.
  }
}

// Dismissible dashboard nudge for the platform-wide alert kinds
// (cert_expiry, patch_status, node_disk_space, node_resource_usage,
// node_offline, node_cert_expiring, control_plane_backup_stale),
// none of which are seeded by default and none of which the setup wizard
// ever mentions. Shown once at least one app exists rather than as an
// onboarding step: a platform-wide rule still has to be created through
// some app's own POST /api/v1/apps/{name}/alerts URL
// (internal/api/alerts.go's handleCreateAlertRule requires the named app
// to exist), so there is nothing to attach it to before "deploy your
// first app" has already happened. Dismissal persists in
// window.localStorage rather than React.useState, since an operator who
// dismisses this should not see it again next session either.
export function AlertingQuickSetupPrompt({
  carrierAppName,
}: {
  carrierAppName: string
}) {
  const [dismissed, setDismissed] = useState(readDismissed)
  const channelsQuery = useNotificationChannelsOptional()
  const channels = channelsQuery.data ?? []
  const [channelId, setChannelId] = useState('')
  const createRule = useCreateAlertRule(carrierAppName)
  const [isEnabling, setIsEnabling] = useState(false)
  const { t } = useTranslation(['alertSetup', 'alertUi'])
  const createChannel = useCreateNotificationChannel()
  const [email, setEmail] = useState('')
  const [emailError, setEmailError] = useState(false)

  if (dismissed) {
    return null
  }

  function dismiss() {
    writeDismissed()
    setDismissed(true)
  }

  const selectedChannelId = channelId || channels[0]?.id || ''

  async function handleEmailSetup() {
    const address = email.trim()
    if (!EMAIL_PATTERN.test(address)) {
      setEmailError(true)
      return
    }
    setEmailError(false)
    setIsEnabling(true)
    try {
      const channel = await createChannel.mutateAsync({
        name: t('emailQuick.channelName'),
        kind: 'email',
        notify_url: address,
      })
      for (const rule of EMAIL_QUICK_RULES) {
        await createRule.mutateAsync({
          name: t(`alertUi:quickSetup.rules.${rule.nameKey}`),
          kind: rule.kind,
          channel_id: channel.id,
          enabled: true,
        })
      }
      toast.add({ title: t('emailQuick.done'), type: 'success' })
      writeDismissed()
      setDismissed(true)
    } catch (error) {
      toast.add({
        title: t('emailQuick.failed'),
        description: error instanceof Error ? error.message : undefined,
        type: 'error',
      })
    } finally {
      setIsEnabling(false)
    }
  }

  async function handleEnable() {
    if (!selectedChannelId) return
    setIsEnabling(true)
    try {
      for (const rule of RECOMMENDED_RULES) {
        const req: CreateAlertRuleRequest = {
          name: t(`alertUi:quickSetup.rules.${rule.nameKey}`),
          kind: rule.kind,
          channel_id: selectedChannelId,
          enabled: true,
        }
        await createRule.mutateAsync(req)
      }
      toast.add({
        title: t('alertUi:quickSetup.enabled'),
        type: 'success',
      })
      writeDismissed()
      setDismissed(true)
    } catch (error) {
      toast.add({
        title: t('alertUi:quickSetup.failed'),
        description: error instanceof Error ? error.message : undefined,
        type: 'error',
      })
    } finally {
      setIsEnabling(false)
    }
  }

  return (
    <Alert>
      <BellRingGlassIcon size="1.4em" />
      <AlertTitle>{t('alertUi:quickSetup.title')}</AlertTitle>
      <AlertDescription>
        {t('alertUi:quickSetup.intro')}{' '}
        {channels.length === 0 ? (
          <>
            {t('alertUi:quickSetup.connectFirst')} <NoChannelsLink />
          </>
        ) : (
          t('alertUi:quickSetup.enableThrough', {
            target:
              channels.length > 1
                ? t('alertUi:quickSetup.channelBelow')
                : channels[0]?.name,
          })
        )}
      </AlertDescription>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        {channels.length === 0 ? (
          <>
            <Input
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder={t('emailQuick.placeholder')}
              aria-label={t('emailQuick.label')}
              aria-invalid={emailError}
              className="h-8 w-56 text-xs"
            />
            <Button
              type="button"
              size="sm"
              disabled={isEnabling}
              onClick={() => {
                void handleEmailSetup()
              }}
            >
              {isEnabling ? t('emailQuick.submitting') : t('emailQuick.submit')}
            </Button>
            <CreateNotificationChannelDialog />
            {emailError ? (
              <span role="alert" className="text-xs text-destructive">
                {t('emailQuick.invalid')}
              </span>
            ) : (
              <span className="text-xs text-muted-foreground">
                {t('emailQuick.hint')}
              </span>
            )}
          </>
        ) : (
          <>
            {channels.length > 1 ? (
              <Select
                value={selectedChannelId}
                onValueChange={(value) => setChannelId(value ?? '')}
              >
                <SelectTrigger
                  className="h-8 w-56 text-xs"
                  aria-label={t('alertUi:quickSetup.channelLabel')}
                >
                  <SelectValue placeholder={t('alertUi:quickSetup.choose')} />
                </SelectTrigger>
                <SelectContent>
                  {channels.map((channel) => (
                    <SelectItem key={channel.id} value={channel.id}>
                      {channel.name} (
                      {labelOf(CHANNEL_KIND_LABEL, channel.kind)})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : null}
            <Button
              type="button"
              size="sm"
              disabled={isEnabling || !selectedChannelId}
              onClick={() => {
                void handleEnable()
              }}
            >
              {isEnabling
                ? t('alertUi:quickSetup.enabling')
                : t('alertUi:quickSetup.enable')}
            </Button>
          </>
        )}
        <Link
          to="/apps/$name/alerts"
          params={{ name: carrierAppName }}
          className="text-xs text-muted-foreground hover:text-foreground"
        >
          {t('alertUi:quickSetup.manual')}
        </Link>
      </div>
      <AlertAction>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t('alertUi:quickSetup.dismiss')}
          title={t('alertUi:quickSetup.dismiss')}
          onClick={dismiss}
        >
          <XGlassIcon size="1.4em" />
        </Button>
      </AlertAction>
    </Alert>
  )
}
