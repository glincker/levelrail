import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMonitors } from '../queries/monitors'
import {
  ChevronDownGlassIcon,
  ChevronUpGlassIcon,
  CirclePlusGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import { STATUS_LIMITS } from '../lib/statusPageHelpers'
import { StatusGroupsManager } from './StatusGroupsManager'
import { AddRunningApps } from './statusSettings/AddRunningApps'
import {
  useCreateStatusComponent,
  useDeleteStatusComponent,
  useStatusComponents,
  useStatusGroups,
  useUpdateStatusComponent,
  type StatusComponent,
  type StatusComponentKind,
} from '../queries/statusPage'
import { TruncatedText } from '@/components/ui/TruncatedText'

const NO_GROUP = '__none__'

function ComponentGroupSelect({ c }: { c: StatusComponent }) {
  const { t } = useTranslation('statusPage')
  const { data: groups } = useStatusGroups()
  const update = useUpdateStatusComponent()
  return (
    <Select
      value={c.group_id || NO_GROUP}
      onValueChange={(v) => {
        update.mutate({
          ...c,
          group_id: typeof v === 'string' && v !== NO_GROUP ? v : '',
        })
      }}
    >
      <SelectTrigger
        className="w-full min-w-32"
        aria-label={t('component.groupLabel', { name: c.display_name })}
      >
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={NO_GROUP}>{t('component.noGroup')}</SelectItem>
        {(groups ?? []).map((g) => (
          <SelectItem key={g.id} value={g.id ?? ''}>
            {g.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

function ComponentDescriptionInput({ c }: { c: StatusComponent }) {
  const { t } = useTranslation('statusPage')
  const update = useUpdateStatusComponent()
  const [value, setValue] = useState(c.description ?? '')
  const save = () => {
    const next = value.trim()
    if (next !== (c.description ?? '')) {
      update.mutate({ ...c, description: next })
    }
  }
  return (
    <>
      <Input
        value={value}
        maxLength={STATUS_LIMITS.description}
        placeholder={t('component.descriptionPlaceholder')}
        aria-label={t('component.descriptionLabel', { name: c.display_name })}
        aria-invalid={update.isError}
        onChange={(e) => {
          setValue(e.target.value)
        }}
        onBlur={save}
        onKeyDown={(e) => {
          if (e.key === 'Enter') save()
        }}
      />
      {update.isError ? (
        <p role="alert" className="text-xs break-words text-destructive">
          {update.error.message}
        </p>
      ) : null}
    </>
  )
}

function ComponentNameInput({ c }: { c: StatusComponent }) {
  const { t } = useTranslation('statusPage')
  const update = useUpdateStatusComponent()
  const [value, setValue] = useState(c.display_name)
  // Synced in place: remounting on a saved rename would drop keyboard focus.
  const [saved, setSaved] = useState(c.display_name)
  if (saved !== c.display_name) {
    setSaved(c.display_name)
    setValue(c.display_name)
  }
  const save = () => {
    const next = value.trim()
    if (!next) setValue(c.display_name)
    else if (next !== c.display_name) {
      update.mutate({ ...c, display_name: next })
    }
  }
  return (
    <>
      <Input
        className="min-w-40 font-medium"
        value={value}
        aria-label={t('components.nameLabel', { name: c.display_name })}
        aria-invalid={update.isError}
        onChange={(e) => {
          setValue(e.target.value)
        }}
        onBlur={save}
        onKeyDown={(e) => {
          if (e.key === 'Enter') save()
        }}
      />
      {update.isError ? (
        <p role="alert" className="text-xs break-words text-destructive">
          {update.error.message}
        </p>
      ) : null}
    </>
  )
}

// Positions are rewritten as list indexes, since new components all start at 0.
function MoveButtons({
  list,
  index,
}: {
  list: StatusComponent[]
  index: number
}) {
  const { t } = useTranslation('statusPage')
  const update = useUpdateStatusComponent()
  const name = list[index]?.display_name ?? ''
  const move = (to: number) => {
    const next = [...list]
    const [item] = next.splice(index, 1)
    if (!item) return
    next.splice(to, 0, item)
    next.forEach((c, position) => {
      if (c.position !== position) update.mutate({ ...c, position })
    })
  }
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        focusableWhenDisabled
        disabled={index <= 0 || update.isPending}
        aria-label={t('components.moveUp', { name })}
        onClick={() => {
          move(index - 1)
        }}
      >
        <ChevronUpGlassIcon className="size-5" aria-hidden="true" />
      </Button>
      <Button
        type="button"
        variant="outline"
        size="sm"
        focusableWhenDisabled
        disabled={index >= list.length - 1 || update.isPending}
        aria-label={t('components.moveDown', { name })}
        onClick={() => {
          move(index + 1)
        }}
      >
        <ChevronDownGlassIcon className="size-5" aria-hidden="true" />
      </Button>
    </>
  )
}

// Empty while monitors are off or unreadable.
function useMonitorOptions() {
  const { data } = useMonitors()
  return Array.isArray(data) ? data : []
}

function AddComponentForm() {
  const { t } = useTranslation('statusPage')
  const [kind, setKind] = useState<StatusComponentKind>('app')
  const [target, setTarget] = useState('')
  const [name, setName] = useState('')
  const create = useCreateStatusComponent()
  const monitors = useMonitorOptions()
  const hints: Record<StatusComponentKind, string> = {
    app: t('components.hintApp'),
    domain: t('components.hintDomain'),
    check: t('components.hintCheck'),
    monitor: t('components.hintMonitor'),
  }

  return (
    <form
      className="space-y-3 rounded-lg border border-border p-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate(
          {
            kind,
            target: target.trim(),
            display_name: name.trim(),
            position: 0,
          },
          {
            onSuccess: () => {
              setTarget('')
              setName('')
              toast.add({ title: t('components.added'), type: 'success' })
            },
          },
        )
      }}
    >
      <div className="grid gap-3 sm:grid-cols-3">
        <Field>
          <FieldLabel htmlFor="sc-kind">{t('components.kind')}</FieldLabel>
          <Select
            value={kind}
            onValueChange={(v) => {
              setKind(v as StatusComponentKind)
              setTarget('')
            }}
          >
            <SelectTrigger id="sc-kind" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="app">{t('components.kindApp')}</SelectItem>
              <SelectItem value="domain">
                {t('components.kindDomain')}
              </SelectItem>
              <SelectItem value="check">{t('components.kindCheck')}</SelectItem>
              {monitors.length > 0 ? (
                <SelectItem value="monitor">
                  {t('components.kindMonitor')}
                </SelectItem>
              ) : null}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="sc-target">{t('components.target')}</FieldLabel>
          {kind === 'monitor' ? (
            <Select
              value={target}
              onValueChange={(v) => {
                if (!v) return
                setTarget(v)
                const picked = monitors.find((m) => m.id === v)
                if (picked && !name.trim()) setName(picked.name)
              }}
            >
              <SelectTrigger id="sc-target" className="w-full">
                <SelectValue placeholder={hints.monitor} />
              </SelectTrigger>
              <SelectContent>
                {monitors.map((m) => (
                  <SelectItem key={m.id} value={m.id}>
                    {m.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          ) : (
            <Input
              id="sc-target"
              value={target}
              placeholder={hints[kind]}
              onChange={(e) => {
                setTarget(e.target.value)
              }}
            />
          )}
        </Field>
        <Field>
          <FieldLabel htmlFor="sc-name">
            {t('components.publicName')}
          </FieldLabel>
          <Input
            id="sc-name"
            value={name}
            placeholder={t('components.publicNamePlaceholder')}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </Field>
      </div>
      <FieldDescription>{t('components.privateNote')}</FieldDescription>
      {create.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}
      <Button type="submit" size="sm" disabled={create.isPending}>
        <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
        {t('components.add')}
      </Button>
    </form>
  )
}

export function StatusComponentsPanel() {
  const { t } = useTranslation('common')
  const { t: tp } = useTranslation('statusPage')
  const { data, isLoading, error } = useStatusComponents()
  const del = useDeleteStatusComponent()
  const [removing, setRemoving] = useState<StatusComponent | null>(null)
  const components = data ?? []
  const { data: monitors } = useMonitors()
  const columns = useMemo<ResponsiveColumn<StatusComponent>[]>(
    () => [
      {
        id: 'name',
        header: tp('components.publicName'),
        primary: true,
        cell: (c) => <ComponentNameInput key={c.id} c={c} />,
      },
      {
        id: 'kind',
        header: tp('components.kind'),
        priority: 2,
        cell: (c) => c.kind,
      },
      {
        id: 'group',
        header: t('component.group', { ns: 'statusPage' }),
        cell: (c) => <ComponentGroupSelect c={c} />,
      },
      {
        id: 'description',
        header: t('component.description', { ns: 'statusPage' }),
        cell: (c) => <ComponentDescriptionInput c={c} />,
      },
      {
        id: 'target',
        header: tp('components.target'),
        cell: (c) => (
          <TruncatedText
            as="span"
            text={
              (c.kind === 'monitor' && Array.isArray(monitors)
                ? monitors.find((m) => m.id === c.target)?.name
                : undefined) ?? c.target
            }
            className="block truncate font-mono text-xs text-muted-foreground"
          />
        ),
      },
    ],
    [t, tp, monitors],
  )

  return (
    <div className="space-y-4">
      <StatusGroupsManager />
      <AddRunningApps />
      <AddComponentForm />
      {isLoading ? (
        <TableSkeleton columnCount={4} rowCount={3} />
      ) : error ? (
        <p className="text-sm text-destructive">{error.message}</p>
      ) : components.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {tp('components.empty')}
        </p>
      ) : (
        <ResponsiveTable
          rows={components}
          columns={columns}
          getRowId={(c) => c.id ?? `${c.kind}:${c.target}`}
          ariaLabel={t('tableLabels.statusComponents')}
          renderActions={(c) => (
            <div className="flex flex-wrap justify-end gap-2">
              <MoveButtons list={components} index={components.indexOf(c)} />
              <Button
                type="button"
                variant="destructive"
                size="sm"
                disabled={del.isPending}
                aria-label={tp('components.removeLabel', {
                  name: c.display_name,
                })}
                onClick={() => {
                  setRemoving(c)
                }}
              >
                <TrashGlassIcon className="size-5" aria-hidden="true" />
                {tp('components.remove')}
              </Button>
            </div>
          )}
        />
      )}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRemoving(null)
            del.reset()
          }
        }}
        title={tp('components.confirmTitle', {
          name: removing?.display_name ?? '',
        })}
        description={tp('components.confirmBody')}
        confirmLabel={tp('components.remove')}
        tone="destructive"
        pending={del.isPending}
        error={del.isError ? del.error.message : null}
        onConfirm={() => {
          if (!removing?.id) return
          del.mutate(removing?.id, {
            onSuccess: () => {
              setRemoving(null)
            },
          })
        }}
      />
    </div>
  )
}
