import { cliSnippets } from '../../lib/cliSnippets'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { InfoGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'
import { toast } from '@/components/ui/toast'
import { formatAge } from '../../lib/format'
import {
  useDeviceActivity,
  useDismissAttentionItem,
  useDismissAttentionItems,
  type DeviceActivityItem,
} from '../../queries/deviceAuth'
import { CliLine } from '../fixit/FixCli'

const MAX_STRIPS = 2

// Expired and denied logins, newest first, that this user has not dismissed.
function useResolvedLogins(): DeviceActivityItem[] {
  const { data } = useDeviceActivity()
  return (data ?? [])
    .filter(
      (i) => !i.dismissed && (i.state === 'expired' || i.state === 'denied'),
    )
    .sort((a, b) => b.expires_at.localeCompare(a.expires_at))
}

// Informational, dismissable notices. Unlike a waiting login they never block
// anything: dismissing hides one for this user, the audit log keeps the record.
// Past two, one summary carries dismiss-all so a flood never stacks up.
export function ResolvedLoginStrips() {
  const resolved = useResolvedLogins()
  return (
    <>
      {resolved.slice(0, MAX_STRIPS).map((item) => (
        <Strip key={item.item_key} item={item} />
      ))}
      {resolved.length > MAX_STRIPS ? <SummaryRow items={resolved} /> : null}
    </>
  )
}

function SummaryRow({ items }: { items: DeviceActivityItem[] }) {
  const { t } = useTranslation('attention', { useSuspense: false })
  const dismissAll = useDismissAttentionItems()
  return (
    <ShellNotice
      kind="resolvedLogins"
      tone="neutral"
      icon={<InfoGlassIcon />}
      text={t('deviceLogin.resolvedSummary', { count: items.length })}
      action={
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="shrink-0"
          disabled={dismissAll.isPending}
          onClick={() => {
            dismissAll.mutate(
              items.map((i) => i.item_key),
              {
                onSuccess: () => {
                  toast.add({
                    title: t('deviceLogin.dismissedAll', {
                      count: items.length,
                    }),
                    type: 'success',
                  })
                },
                onError: (error) => {
                  toast.add({ title: error.message, type: 'error' })
                },
              },
            )
          }}
        >
          {t('deviceLogin.dismissAll')}
        </Button>
      }
      details={
        <>
          <CliLine
            step={{
              label: t('deviceLogin.startOverHint'),
              command: cliSnippets.deviceLogin(),
            }}
          />
          <Button size="sm" variant="outline" render={<Link to="/status" />}>
            {t('deviceLogin.viewStatus')}
          </Button>
        </>
      }
    />
  )
}

function Strip({ item }: { item: DeviceActivityItem }) {
  const { t } = useTranslation('attention', { useSuspense: false })
  const dismiss = useDismissAttentionItem()
  const name =
    item.client_name ||
    item.user_agent.split(' ')[0] ||
    t('deviceLogin.unknownDevice')
  const meta = [item.requester_ip, formatAge(item.expires_at)]
    .filter(Boolean)
    .join(', ')

  return (
    <ShellNotice
      kind="resolvedLogin"
      instance={item.item_key}
      tone="neutral"
      icon={<InfoGlassIcon />}
      text={
        item.state === 'expired'
          ? t('deviceLogin.resolvedExpired', { name })
          : t('deviceLogin.resolvedDenied', { name })
      }
      dismissLabel={t('deviceLogin.dismiss')}
      onDismiss={() => {
        if (dismiss.isPending) return
        dismiss.mutate(item.item_key, {
          onSuccess: () => {
            toast.add({ title: t('deviceLogin.dismissed'), type: 'success' })
          },
          onError: (error) => {
            toast.add({ title: error.message, type: 'error' })
          },
        })
      }}
      details={
        <>
          <p className="text-xs">{meta}</p>
          <CliLine
            step={{
              label: t('deviceLogin.startOverHint'),
              command: cliSnippets.deviceLogin(),
            }}
          />
          <Button
            size="sm"
            variant="outline"
            render={
              <Link
                to="/settings/audit-log"
                search={{ path: item.audit_path }}
              />
            }
          >
            {t('deviceLogin.viewAudit')}
          </Button>
        </>
      }
    />
  )
}
