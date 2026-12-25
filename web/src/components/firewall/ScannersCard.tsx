import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { RelativeTime } from '@/components/kit'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { toast } from '@/components/ui/toast'
import { RuleSelect } from '../rules/RuleSelect'
import {
  useDismissFirewallScanner,
  useFirewallScanners,
  useFirewallSettings,
  useSaveFirewallSettings,
  type FwScanMode,
  type FwSettingsInput,
} from '../../queries/firewallEdge'
import { settingsInput } from './firewallSettings'
import { LoadError } from './LoadError'
import { ScannerPathsDialog } from './ScannerPathsDialog'
import type { FirewallActions } from './useFirewallActions'

/** ScannersCard suggests clients that probe known bad paths or hit many missing pages, each with a one click block. */
export function ScannersCard({ actions }: { actions: FirewallActions }) {
  const { t } = useTranslation('firewall')
  const scanners = useFirewallScanners()
  const { data: settings } = useFirewallSettings()
  const save = useSaveFirewallSettings()
  const dismiss = useDismissFirewallScanner()
  const [editing, setEditing] = useState(false)

  function fail(e: Error) {
    toast.add({
      title: t('actions.failed'),
      description: e.message,
      type: 'error',
    })
  }

  function apply(change: Partial<FwSettingsInput>, after?: () => void) {
    if (!settings) return
    save.mutate(
      { ...settingsInput(settings), ...change },
      { onSuccess: after, onError: fail },
    )
  }

  const modes: { value: FwScanMode; label: string }[] = [
    { value: 'off', label: t('mode.off') },
    { value: 'suggest', label: t('scanners.suggest') },
  ]
  // Blocking works through automatic bans, so it is only offered while they are on.
  if (settings?.bans_enabled) {
    modes.push({ value: 'block', label: t('scanners.block') })
  }

  return (
    <Card className="min-w-0">
      <CardHeader>
        <CardTitle>{t('scanners.title')}</CardTitle>
        <CardDescription>{t('scanners.help')}</CardDescription>
        {settings ? (
          <div
            data-slot="card-action"
            className="flex flex-wrap items-center gap-2"
          >
            <RuleSelect
              aria-label={t('scanners.mode')}
              value={settings.scanner_mode}
              disabled={save.isPending}
              options={modes}
              onChange={(e) =>
                apply({ scanner_mode: e.target.value as FwScanMode })
              }
            />
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setEditing(true)}
            >
              {t('scanners.editPaths')}
            </Button>
          </div>
        ) : null}
      </CardHeader>
      <CardContent>
        {scanners.error ? (
          <LoadError
            compact
            error={scanners.error}
            onRetry={() => void scanners.refetch()}
          />
        ) : scanners.data && scanners.data.length > 0 ? (
          <ul className="divide-y">
            {scanners.data.map((s) => (
              <li
                key={s.ip}
                className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2 text-sm"
              >
                <div className="min-w-0 flex-1 basis-56">
                  <p>
                    <span className="font-mono">{s.ip}</span>{' '}
                    <span className="text-xs text-muted-foreground">
                      {s.kind === 'probe_paths'
                        ? t('scanners.probes', { count: s.probes })
                        : t('scanners.missing', { count: s.not_found })}
                      , <RelativeTime at={s.last_seen} />
                    </span>
                  </p>
                  <p className="font-mono text-xs break-all text-muted-foreground">
                    {s.paths.join(' ')}
                  </p>
                </div>
                <Button
                  type="button"
                  size="sm"
                  aria-label={t('scanners.blockFor', { ip: s.ip })}
                  onClick={() =>
                    actions.blockIp(s.ip, { note: t('scanners.note') })
                  }
                >
                  {t('ipList.block')}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  disabled={dismiss.isPending}
                  aria-label={t('scanners.dismissFor', { ip: s.ip })}
                  onClick={() => dismiss.mutate(s.ip, { onError: fail })}
                >
                  {t('scanners.dismiss')}
                </Button>
              </li>
            ))}
          </ul>
        ) : (
          <EmptyState
            compact
            icon={<ShieldCheckGlassIcon className="size-6 text-tone-success" />}
            title={t('scanners.emptyTitle')}
            description={t('scanners.emptyHelp')}
          />
        )}
      </CardContent>
      {settings && editing ? (
        <ScannerPathsDialog
          onClose={() => setEditing(false)}
          paths={settings.scanner_paths}
          defaults={settings.default_scanner_paths}
          max={settings.max_scanner_paths}
          pending={save.isPending}
          onSave={(scanner_paths) =>
            apply({ scanner_paths }, () => setEditing(false))
          }
        />
      ) : null}
    </Card>
  )
}
