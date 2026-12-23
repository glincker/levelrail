import { formatDateTime } from '@/lib/formatDate'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  useDeleteDeployFreeze,
  useSaveDeployFreeze,
  type DeployFreeze,
  type DeployFreezeInput,
} from '../../queries/deployFreezes'
import { FreezeDialog } from './FreezeDialog'
import { TruncatedText } from '@/components/ui/TruncatedText'

const WEEKDAY_KEYS = [
  'weekdays.0',
  'weekdays.1',
  'weekdays.2',
  'weekdays.3',
  'weekdays.4',
  'weekdays.5',
  'weekdays.6',
] as const

export function FreezeRow({
  freeze,
  canWrite,
}: Readonly<{ freeze: DeployFreeze; canWrite: boolean }>) {
  const { t } = useTranslation('deployFreezes')
  const save = useSaveDeployFreeze()
  const del = useDeleteDeployFreeze()
  const [editing, setEditing] = useState(false)
  const [err, setErr] = useState<string | null>(null)

  const when =
    freeze.kind === 'once'
      ? `${formatDateTime(freeze.starts_at)} - ${formatDateTime(freeze.ends_at)}`
      : t('weeklySummary', {
          days: (freeze.weekdays ?? [])
            .map((d) => t(WEEKDAY_KEYS[d] ?? WEEKDAY_KEYS[0]))
            .join(', '),
          time: freeze.start_time,
          minutes: freeze.duration_minutes,
          zone: freeze.timezone,
        })
  const scope =
    freeze.scope === 'all'
      ? t('scopes.all')
      : freeze.scope === 'environment'
        ? t('scopeEnvironment', { name: freeze.environment })
        : t('scopeApps', { apps: (freeze.apps ?? []).join(', ') })

  const toggle = (enabled: boolean) => {
    const body: DeployFreezeInput = {
      name: freeze.name,
      kind: freeze.kind,
      starts_at: freeze.starts_at,
      ends_at: freeze.ends_at,
      weekdays: freeze.weekdays,
      start_time: freeze.start_time,
      duration_minutes: freeze.duration_minutes,
      timezone: freeze.timezone,
      scope: freeze.scope,
      environment: freeze.environment,
      apps: freeze.apps,
      reason: freeze.reason,
      enabled,
    }
    save.mutate(
      { id: freeze.id, body },
      { onError: (e) => toast.add({ type: 'error', title: e.message }) },
    )
  }

  return (
    <li className="flex flex-wrap items-center gap-3 rounded-md border border-border px-3 py-2">
      <Switch
        checked={freeze.enabled}
        disabled={!canWrite || save.isPending}
        onCheckedChange={toggle}
        size="sm"
        aria-label={t('enabledFor', { name: freeze.name })}
      />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <TruncatedText
            as="span"
            text={freeze.name}
            className="truncate text-sm font-medium"
          />
          <Badge variant="outline">{t(`kinds.${freeze.kind}`)}</Badge>
        </div>
        <p className="text-xs text-muted-foreground">
          {when} · {scope}
        </p>
        {freeze.reason ? (
          <p className="text-xs text-muted-foreground">{freeze.reason}</p>
        ) : null}
      </div>
      {canWrite ? (
        <div className="flex gap-1">
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setEditing(true)}
          >
            {t('edit')}
          </Button>
          <ConfirmAction
            title={t('deleteTitle', { name: freeze.name })}
            consequences={[t('deleteConsequence')]}
            confirmLabel={t('delete')}
            pendingLabel={t('deleting')}
            pending={del.isPending}
            error={err}
            onOpenChange={() => {
              del.reset()
              setErr(null)
            }}
            onConfirm={(close) => {
              del.mutate(freeze.id, {
                onSuccess: () => {
                  toast.add({ title: t('deleted'), type: 'success' })
                  close()
                },
                onError: (e) => setErr(e.message),
              })
            }}
            trigger={(open) => (
              <Button type="button" size="sm" variant="outline" onClick={open}>
                {t('delete')}
              </Button>
            )}
          />
        </div>
      ) : null}
      {editing ? (
        <FreezeDialog open onOpenChange={setEditing} freeze={freeze} />
      ) : null}
    </li>
  )
}

// ref: 8de840d63baa
