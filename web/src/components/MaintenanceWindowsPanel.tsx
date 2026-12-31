import { useState } from 'react'
import { CronPreview } from './CronPreview'
import { parseCron } from '../lib/cronNext'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { CalendarGlassIcon, CirclePlusGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { EmptyState } from '@/components/ui/empty-state'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import {
  useCalendarFeed,
  useCreateCalendarFeed,
  useDeleteMaintenanceWindow,
  useRevokeCalendarFeed,
  useMaintenanceWindows,
  useSaveMaintenanceWindow,
} from '../queries/alertNoise'
import type { MaintenanceScope, MaintenanceWindow } from '../types/alertNoise'
import { formatDateTime } from '@/lib/formatDate'
import { serverUrl, useServerBase } from '../lib/serverAddress'
import { LoadError } from './LoadError'
import { AppNameChecklist, NodeNameChecklist } from './NameChecklist'

const SCOPES: MaintenanceScope[] = ['all', 'app', 'node']

function browserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone
  } catch {
    return 'UTC'
  }
}

function WindowDialog({
  existing,
  trigger,
  label,
}: {
  existing?: MaintenanceWindow
  trigger: React.ReactElement
  label: React.ReactNode
}) {
  const [open, setOpen] = useState(false)
  const [name, setName] = useState(existing?.name ?? '')
  const [cron, setCron] = useState(existing?.cron ?? '0 3 * * 0')
  const [duration, setDuration] = useState(existing?.duration ?? '2h')
  const [timezone, setTimezone] = useState(
    existing?.timezone ?? browserTimezone(),
  )
  const { t: tm } = useTranslation('maintenance')
  const [scope, setScope] = useState<MaintenanceScope>(existing?.scope ?? 'all')
  const [targets, setTargets] = useState(existing?.targets ?? [])
  const [enabled, setEnabled] = useState(existing?.enabled ?? true)
  const save = useSaveMaintenanceWindow()

  function handleOpenChange(next: boolean) {
    if (next) {
      setName(existing?.name ?? '')
      setCron(existing?.cron ?? '0 3 * * 0')
      setDuration(existing?.duration ?? '2h')
      setTimezone(existing?.timezone ?? browserTimezone())
      setScope(existing?.scope ?? 'all')
      setTargets(existing?.targets ?? [])
      setEnabled(existing?.enabled ?? true)
      save.reset()
    }
    setOpen(next)
  }

  function submit() {
    save.mutate(
      {
        id: existing?.id,
        name: name.trim(),
        cron: cron.trim(),
        duration: duration.trim(),
        timezone: timezone.trim(),
        scope,
        targets,
        enabled,
      },
      {
        onSuccess: () => {
          setOpen(false)
          toast.add({ title: tm('windows.saved'), type: 'success' })
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={<DialogTrigger render={trigger}>{label}</DialogTrigger>}
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {tm(existing ? 'windows.editTitle' : 'windows.newTitle')}
          </DialogTitle>
          <DialogDescription>{tm('windows.description')}</DialogDescription>
        </ModalHeader>
        <div className="space-y-3">
          <Field>
            <FieldLabel htmlFor="mw-name">{tm('windows.name')}</FieldLabel>
            <Input
              id="mw-name"
              value={name}
              onChange={(e) => {
                setName(e.target.value)
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="mw-cron">{tm('windows.cron')}</FieldLabel>
            <Input
              id="mw-cron"
              className="font-mono"
              value={cron}
              onChange={(e) => {
                setCron(e.target.value)
              }}
            />
          </Field>
          {cron.trim() ? <CronPreview cron={cron} timezone={timezone} /> : null}
          <div className="grid grid-cols-2 gap-3">
            <Field>
              <FieldLabel htmlFor="mw-duration">
                {tm('windows.duration')}
              </FieldLabel>
              <Input
                id="mw-duration"
                value={duration}
                onChange={(e) => {
                  setDuration(e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="mw-tz">{tm('windows.timezone')}</FieldLabel>
              <Input
                id="mw-tz"
                value={timezone}
                onChange={(e) => {
                  setTimezone(e.target.value)
                }}
              />
            </Field>
          </div>
          <Field>
            <FieldLabel htmlFor="mw-scope">
              {tm('windows.appliesTo')}
            </FieldLabel>
            <Select
              value={scope}
              onValueChange={(v) => {
                setScope(v as MaintenanceScope)
                setTargets([])
              }}
            >
              <SelectTrigger id="mw-scope" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SCOPES.map((s) => (
                  <SelectItem key={s} value={s}>
                    {tm(`windows.scopeOption.${s}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          {scope === 'app' ? (
            <AppNameChecklist
              id="mw-targets"
              label={tm('windows.appNames')}
              value={targets}
              onChange={setTargets}
            />
          ) : null}
          {scope === 'node' ? (
            <NodeNameChecklist
              id="mw-targets"
              label={tm('windows.nodeNames')}
              value={targets}
              onChange={setTargets}
            />
          ) : null}
          {scope !== 'app' ? (
            <p className="text-sm text-muted-foreground">
              {tm('silence.windowNeedsRoot')}
            </p>
          ) : null}
          <label
            className="flex items-center gap-2 text-sm"
            htmlFor="mw-enabled"
          >
            <Switch
              id="mw-enabled"
              checked={enabled}
              onCheckedChange={setEnabled}
            />
            {tm('windows.enabled')}
          </label>
          {save.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {save.error.message}
            </p>
          ) : null}
        </div>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              setOpen(false)
            }}
          >
            {tm('windows.cancel')}
          </Button>
          <Button
            type="button"
            disabled={save.isPending || !parseCron(cron)}
            onClick={submit}
          >
            {tm(save.isPending ? 'windows.saving' : 'windows.save')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

function WindowActions({ window: w }: { window: MaintenanceWindow }) {
  const del = useDeleteMaintenanceWindow()
  const { t: tm } = useTranslation('maintenance')
  // The server says who may change a window; older servers send nothing.
  if (w.can_change === false) return null
  return (
    <span className="flex flex-wrap justify-end gap-2">
      <WindowDialog
        existing={w}
        trigger={<Button type="button" variant="outline" size="sm" />}
        label={tm('windows.edit')}
      />
      <Button
        type="button"
        variant="destructive"
        size="sm"
        disabled={del.isPending}
        onClick={() => {
          if (w.id) {
            del.mutate(w.id, {
              onSuccess: () => {
                toast.add({ title: tm('windows.deleted'), type: 'success' })
              },
            })
          }
        }}
      >
        {tm('windows.delete')}
      </Button>
    </span>
  )
}

const windowColumns = (
  tm: TFunction<'maintenance'>,
): ResponsiveColumn<MaintenanceWindow>[] => [
  {
    id: 'name',
    header: tm('windows.name'),
    primary: true,
    cell: (w) => <span className="font-medium text-foreground">{w.name}</span>,
  },
  {
    id: 'state',
    header: tm('windows.state'),
    cell: (w) => {
      const state = !w.enabled ? 'disabled' : w.active ? 'active' : 'idle'
      return (
        <Badge
          variant={
            state === 'active'
              ? 'warning'
              : state === 'idle'
                ? 'outline'
                : 'muted'
          }
        >
          {tm(`windows.states.${state}`)}
        </Badge>
      )
    },
  },
  {
    id: 'schedule',
    header: tm('windows.schedule'),
    priority: 2,
    cell: (w) => (
      <span className="font-mono text-xs break-words text-muted-foreground">
        {tm('windows.scheduleValue', {
          cron: w.cron,
          zone: w.timezone ?? 'UTC',
          duration: w.duration,
        })}
      </span>
    ),
  },
  {
    id: 'scope',
    header: tm('windows.appliesTo'),
    priority: 3,
    cell: (w) => (
      <span className="text-muted-foreground">
        {tm(`windows.scopeValue.${w.scope}`, {
          targets: (w.targets ?? []).join(', '),
        })}
      </span>
    ),
  },
  {
    id: 'next',
    header: tm('windows.nextStart'),
    priority: 2,
    cell: (w) => (
      <span className="text-muted-foreground">
        {w.next_start ? formatDateTime(new Date(w.next_start)) : '-'}
      </span>
    ),
  },
]

// The link is only known right after creating it, so it lives in mutation state.
function CalendarFeedRow() {
  const { t } = useTranslation('common')
  const feed = useCalendarFeed()
  const create = useCreateCalendarFeed()
  const revoke = useRevokeCalendarFeed()
  const { base } = useServerBase()
  const made = create.data
  const link = made ? made.url || serverUrl(base, made.path) : undefined
  const active = feed.data?.active ?? false
  const failure = feed.error ?? create.error ?? revoke.error
  // Replacing or revoking breaks every subscribed calendar, so both ask first.
  const [confirming, setConfirming] = useState<'replace' | 'revoke' | null>(
    null,
  )

  function confirm() {
    if (confirming === 'replace') create.mutate()
    if (confirming === 'revoke') {
      revoke.mutate(undefined, {
        onSuccess: () => {
          create.reset()
        },
      })
    }
    setConfirming(null)
  }

  return (
    <div className="space-y-2 rounded-lg border border-border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <CalendarGlassIcon className="size-6 shrink-0" aria-hidden="true" />
          <div className="min-w-0">
            <p className="text-sm font-medium">{t('calendarFeed.title')}</p>
            <p className="text-sm text-muted-foreground">
              {t('calendarFeed.description')}
            </p>
          </div>
        </div>
        <div className="flex gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={create.isPending || feed.isLoading || feed.isError}
            onClick={() => {
              if (active) setConfirming('replace')
              else create.mutate()
            }}
          >
            {t(active ? 'calendarFeed.replace' : 'calendarFeed.create')}
          </Button>
          {active ? (
            <Button
              type="button"
              size="sm"
              variant="destructive"
              disabled={revoke.isPending}
              onClick={() => {
                setConfirming('revoke')
              }}
            >
              {t('calendarFeed.revoke')}
            </Button>
          ) : null}
        </div>
      </div>
      {link ? (
        <>
          <CommandBlock
            code={link}
            prompt={false}
            wrap
            label={t('calendarFeed.linkLabel')}
          />
          <p className="text-sm text-muted-foreground">
            {t('calendarFeed.shownOnce')}
          </p>
        </>
      ) : null}
      {failure ? (
        <p role="alert" className="text-sm text-destructive">
          {failure.message}
        </p>
      ) : null}
      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) setConfirming(null)
        }}
        title={t(
          confirming === 'revoke'
            ? 'calendarFeed.revokeTitle'
            : 'calendarFeed.replaceTitle',
        )}
        description={t('calendarFeed.breaksSubscribers')}
        confirmLabel={t(
          confirming === 'revoke'
            ? 'calendarFeed.revoke'
            : 'calendarFeed.replace',
        )}
        tone="destructive"
        onConfirm={confirm}
      />
    </div>
  )
}

export function MaintenanceWindowsPanel() {
  const { data, isLoading, error, refetch } = useMaintenanceWindows()
  const windows = data ?? []
  const { t } = useTranslation('common')
  const { t: tm } = useTranslation('maintenance')
  const createLabel = (
    <>
      <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
      {tm('windows.newWindow')}
    </>
  )

  return (
    <section className="space-y-3" aria-label={tm('windows.sectionLabel')}>
      <div className="flex justify-end">
        <WindowDialog
          trigger={<Button size="sm" type="button" />}
          label={createLabel}
        />
      </div>
      {isLoading ? (
        <TableSkeleton columnCount={6} rowCount={3} />
      ) : error ? (
        <LoadError
          error={error}
          onRetry={() => {
            void refetch()
          }}
        />
      ) : windows.length === 0 ? (
        <EmptyState
          icon={<CalendarGlassIcon className="size-6" />}
          title={tm('windows.emptyTitle')}
          description={tm('windows.emptyDescription')}
          action={
            <WindowDialog
              trigger={<Button size="sm" type="button" />}
              label={createLabel}
            />
          }
        />
      ) : (
        <ResponsiveTable
          rows={windows}
          columns={windowColumns(tm)}
          getRowId={(w) => w.id ?? w.name}
          ariaLabel={t('tableLabels.maintenanceWindows')}
          renderActions={(w) => <WindowActions window={w} />}
        />
      )}
      <CalendarFeedRow />
    </section>
  )
}
