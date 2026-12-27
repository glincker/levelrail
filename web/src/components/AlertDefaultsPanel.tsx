import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/ui/empty-state'
import { Switch } from '@/components/ui/switch'
import { Skeleton } from '@/components/ui/skeleton'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { toast } from '@/components/ui/toast'
import { AlertKindGuidance } from './AlertKindGuidance'
import { isAlertKindCopyKind } from './alertKindCopy'
import {
  DIGEST_ON_SCHEDULE,
  useDefaultAlertSettings,
  useUpdateDefaultAlertSettings,
  useDefaultAlerts,
  useDigestPreview,
  useResetDefaultAlerts,
  useSetDefaultAlertEnabled,
  type DefaultAlert,
} from '../queries/alertDefaults'
import { useRootAnswer } from '../hooks/useIsRoot'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ModalShell } from '@/components/ui/modal-shell'

const SEVERITY_VARIANT: Record<string, 'info' | 'warning' | 'destructive'> = {
  info: 'info',
  warning: 'warning',
  critical: 'destructive',
}

// Read only: the server renders the digest and sends nothing.
function DigestPreview() {
  const { t } = useTranslation('alertSetup')
  const [open, setOpen] = useState(false)
  const preview = useDigestPreview(open)
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => setOpen(true)}
      >
        {t('digestPreview.open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        title={t('digestPreview.title')}
        subtitle={t('digestPreview.notSent')}
      >
        {preview.isPending ? <Skeleton className="h-24 w-full" /> : null}
        {preview.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {preview.error.message}
          </p>
        ) : null}
        {preview.data ? (
          <div className="space-y-3 text-sm">
            <p className="font-medium break-words">{preview.data.subject}</p>
            <pre className="font-sans break-words whitespace-pre-wrap">
              {preview.data.text}
            </pre>
          </div>
        ) : null}
      </ModalShell>
    </>
  )
}

export function AlertDefaultsPanel() {
  const { t } = useTranslation('inbox')
  const defaults = useDefaultAlerts()
  const set = useSetDefaultAlertEnabled()
  const reset = useResetDefaultAlerts()
  const settings = useDefaultAlertSettings()
  const updateSettings = useUpdateDefaultAlertSettings()
  const { root } = useRootAnswer()

  function updateSetting(
    patch: { enabled: boolean } | { digest_schedule: string },
    errorKey: 'defaults.masterError' | 'defaults.digestError',
  ) {
    updateSettings.mutate(patch, {
      onError: () => toast.add({ title: t(errorKey), type: 'error' }),
    })
  }

  function resetAll() {
    reset.mutate(undefined, {
      onSuccess: () =>
        toast.add({ title: t('defaults.resetToast'), type: 'success' }),
      onError: () =>
        toast.add({ title: t('defaults.resetError'), type: 'error' }),
    })
  }

  function severityLabel(severity: string): string {
    switch (severity) {
      case 'info':
        return t('defaults.severity.info')
      case 'warning':
        return t('defaults.severity.warning')
      case 'critical':
        return t('defaults.severity.critical')
      default:
        return severity
    }
  }

  function toggle(alert: DefaultAlert, enabled: boolean) {
    set.mutate(
      { id: alert.id, enabled },
      {
        onSuccess: () => {
          toast.add({
            title: t(
              enabled ? 'defaults.enabledToast' : 'defaults.disabledToast',
              {
                name: alert.name,
              },
            ),
            type: 'success',
          })
        },
        onError: () => {
          toast.add({
            title: t('defaults.toggleError', { name: alert.name }),
            type: 'error',
          })
        },
      },
    )
  }

  if (defaults.isPending) {
    return <TableSkeleton columnCount={2} />
  }
  if (defaults.isError) {
    return <p className="text-sm text-destructive">{t('defaults.loadError')}</p>
  }
  const list = defaults.data
  return (
    <div className="space-y-4">
      <div className="flex items-start justify-between gap-3">
        <p className="text-sm text-muted-foreground">
          {t('defaults.description')}
        </p>
        <Button
          variant="outline"
          size="sm"
          disabled={root !== true || reset.isPending}
          onClick={resetAll}
        >
          {t('defaults.reset')}
        </Button>
      </div>
      {root === false ? (
        <p className="text-sm text-muted-foreground">
          {t('defaults.rootOnly')}
        </p>
      ) : null}
      {settings.data ? (
        <div className="divide-y rounded-lg border">
          <div className="flex items-center justify-between gap-3 p-3">
            <div className="min-w-0">
              <p className="text-sm font-medium">{t('defaults.master')}</p>
              <p className="text-xs text-muted-foreground">
                {t('defaults.masterHint')}
              </p>
            </div>
            <Switch
              aria-label={t('defaults.master')}
              checked={settings.data.enabled}
              disabled={root !== true || updateSettings.isPending}
              onCheckedChange={(v) =>
                updateSetting({ enabled: v }, 'defaults.masterError')
              }
            />
          </div>
          <div className="flex items-center justify-between gap-3 p-3">
            <div className="min-w-0">
              <p className="text-sm font-medium">{t('defaults.digest')}</p>
              <p className="text-xs text-muted-foreground">
                {t('defaults.digestHint')}
              </p>
            </div>
            <div className="ml-auto">
              <DigestPreview />
            </div>
            <Switch
              aria-label={t('defaults.digest')}
              checked={settings.data.digest_schedule !== 'off'}
              disabled={root !== true || updateSettings.isPending}
              onCheckedChange={(v) =>
                updateSetting(
                  { digest_schedule: v ? DIGEST_ON_SCHEDULE : 'off' },
                  'defaults.digestError',
                )
              }
            />
          </div>
        </div>
      ) : null}
      {list.length === 0 ? (
        <EmptyState
          icon={<BellGlassIcon className="size-6" aria-hidden="true" />}
          title={t('defaults.emptyTitle')}
          description={t('defaults.emptyBody')}
        />
      ) : (
        <ul className="divide-y rounded-lg border">
          {list.map((a) => (
            <li
              key={a.id}
              className="flex items-center justify-between gap-3 p-3"
            >
              <div className="min-w-0 space-y-1">
                <TruncatedText
                  as="p"
                  text={a.name}
                  className="truncate text-sm font-medium"
                />
                <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                  <Badge variant={SEVERITY_VARIANT[a.severity] ?? 'outline'}>
                    {severityLabel(a.severity)}
                  </Badge>
                  {a.firing ? (
                    <Badge variant="destructive">{t('defaults.firing')}</Badge>
                  ) : null}
                </div>
                {isAlertKindCopyKind(a.kind) ? (
                  <AlertKindGuidance kind={a.kind} />
                ) : null}
              </div>
              <Switch
                aria-label={t('defaults.toggleLabel', { name: a.name })}
                checked={a.enabled}
                disabled={root !== true || set.isPending}
                onCheckedChange={(v) => toggle(a, v)}
              />
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
