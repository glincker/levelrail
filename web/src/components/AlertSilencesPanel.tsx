import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { BellOffGlassIcon, CirclePlusGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { EmptyState } from '@/components/ui/empty-state'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast, useUndoable } from '@/components/ui/toast'
import {
  useCreateSilence,
  useExpireSilence,
  useSilences,
} from '../queries/alertNoise'
import { silencePreviewQuery, useSilencePreview } from '../queries/alertTuning'
import { useDebouncedValue } from '@/hooks/useDebouncedValue'
import type { Severity, Silence, SilenceMatchers } from '../types/alertNoise'
import { formatDateTime } from '@/lib/formatDate'
import { ALERT_ROUTE_KINDS } from '../types/alertRoutes'
import { alertKindLabel } from './alertKindCopy'
import {
  AppNameChecklist,
  NameChecklist,
  NodeNameChecklist,
} from './NameChecklist'

const SEVERITIES: Severity[] = ['info', 'warning', 'critical']
const GO_DURATION = /^(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+$/

function describeMatchers(
  m: SilenceMatchers,
  tm: TFunction<'maintenance'>,
): string {
  const parts: string[] = []
  const add = (name: string, values: string[] | undefined) => {
    if (values && values.length > 0) parts.push(`${name}: ${values.join(', ')}`)
  }
  add(tm('silence.matchApp'), m.apps)
  add(tm('silence.matchRule'), m.rule_ids)
  add(tm('silence.matchNode'), m.nodes)
  add(tm('silence.matchKind'), m.kinds)
  add(tm('silence.matchSeverity'), m.severities)
  add(tm('silence.matchMetric'), m.metrics)
  for (const [k, v] of Object.entries(m.labels ?? {})) parts.push(`${k}=${v}`)
  return parts.join(' / ')
}

const PREVIEW_TYPING_MS = 400
const EXTEND_BY_MS = 60 * 60 * 1000

function SilenceReach({ matchers }: { matchers: SilenceMatchers }) {
  const { t: tm } = useTranslation('maintenance')
  const query = useDebouncedValue(
    silencePreviewQuery(matchers),
    PREVIEW_TYPING_MS,
  )
  const { data } = useSilencePreview(query, true)
  if (!data || query === '') return null
  return (
    <div role="status" className="space-y-1 text-sm">
      <p className="text-muted-foreground">
        {tm('silence.covers', { total: data.rules })}
      </p>
      {data.allowed ? null : (
        <p className="text-destructive">
          {tm(data.needs_root ? 'silence.needsRoot' : 'silence.needsWrite')}
        </p>
      )}
    </div>
  )
}

function CreateSilenceDialog() {
  const { t: tm } = useTranslation('maintenance')
  const [open, setOpen] = useState(false)
  const { t: to } = useTranslation('observability')
  const [apps, setApps] = useState<string[]>([])
  const [nodes, setNodes] = useState<string[]>([])
  const [kinds, setKinds] = useState<string[]>([])
  const [severities, setSeverities] = useState<Severity[]>([])
  const [duration, setDuration] = useState('1h')
  const [reason, setReason] = useState('')
  const [formError, setFormError] = useState('')
  const create = useCreateSilence()

  const matchers: SilenceMatchers = {
    apps,
    nodes,
    kinds,
    severities,
  }

  function submit() {
    if (describeMatchers(matchers, tm) === '') {
      setFormError(tm('silence.errorNoMatcher'))
      return
    }
    if (!GO_DURATION.test(duration)) {
      setFormError(tm('silence.errorDuration'))
      return
    }
    setFormError('')
    create.mutate(
      { matchers, duration, reason: reason.trim() || undefined },
      {
        onSuccess: () => {
          setOpen(false)
          toast.add({
            title: tm('silence.silencedFor', { duration }),
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <>
      <Button
        size="sm"
        onClick={() => {
          setApps([])
          setNodes([])
          setKinds([])
          setSeverities([])
          setDuration('1h')
          setReason('')
          setFormError('')
          create.reset()
          setOpen(true)
        }}
      >
        <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
        {tm('silence.newSilence')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={tm('silence.newSilence')}
        subtitle={tm('silence.dialogDescription')}
        focusBody
      >
        <div className="grid gap-4">
          <div className="space-y-3">
            <AppNameChecklist
              id="silence-apps"
              label={tm('silence.apps')}
              value={apps}
              onChange={setApps}
            />
            <NodeNameChecklist
              id="silence-nodes"
              label={tm('silence.nodes')}
              value={nodes}
              onChange={setNodes}
            />
            <NameChecklist
              id="silence-kinds"
              label={tm('silence.kinds')}
              options={ALERT_ROUTE_KINDS}
              labelFor={(kind) => alertKindLabel(to, kind)}
              value={kinds}
              onChange={setKinds}
            />
            <fieldset className="flex flex-wrap gap-4">
              <legend className="mb-1 text-sm font-medium">
                {tm('silence.severity')}
              </legend>
              {SEVERITIES.map((s) => (
                <label key={s} className="flex items-center gap-2 text-sm">
                  <Checkbox
                    checked={severities.includes(s)}
                    onCheckedChange={(checked) => {
                      setSeverities((cur) =>
                        checked ? [...cur, s] : cur.filter((x) => x !== s),
                      )
                    }}
                  />
                  {tm(`silence.severityLevel.${s}`)}
                </label>
              ))}
            </fieldset>
            <Field>
              <FieldLabel htmlFor="silence-duration">
                {tm('silence.duration')}
              </FieldLabel>
              <Input
                id="silence-duration"
                value={duration}
                onChange={(e) => {
                  setDuration(e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="silence-reason">
                {tm('silence.reason')}
              </FieldLabel>
              <Input
                id="silence-reason"
                placeholder={tm('silence.reasonPlaceholder')}
                value={reason}
                onChange={(e) => {
                  setReason(e.target.value)
                }}
              />
            </Field>
            <SilenceReach matchers={matchers} />
            {formError || create.isError ? (
              <p role="alert" className="text-sm text-destructive">
                {formError || create.error?.message}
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
              {tm('silence.cancel')}
            </Button>
            <Button type="button" disabled={create.isPending} onClick={submit}>
              {create.isPending ? tm('silence.creating') : tm('silence.create')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

function SilenceActions({ silence }: { silence: Silence }) {
  const { t } = useTranslation('common')
  const { t: tm } = useTranslation('maintenance')
  const expire = useExpireSilence()
  const create = useCreateSilence()
  const [extending, setExtending] = useState(false)
  const undoable = useUndoable()
  const [ending, setEnding] = useState(false)
  if (silence.status === 'expired') return null
  if (silence.source === 'maintenance') {
    return (
      <span className="text-xs text-muted-foreground">
        {tm('silence.endsWithMaintenance', {
          domain: silence.maintenance_domain ?? '',
        })}
      </span>
    )
  }
  if (silence.can_change === false) return null

  // The replacement is made first, so a failure never leaves alerts unmuted.
  const extend = async () => {
    setExtending(true)
    try {
      await create.mutateAsync({
        matchers: silence.matchers,
        reason: silence.reason,
        ...(silence.status === 'pending'
          ? { starts_at: silence.starts_at }
          : {}),
        ends_at: new Date(
          Date.parse(silence.ends_at) + EXTEND_BY_MS,
        ).toISOString(),
      })
    } catch (err) {
      setExtending(false)
      toast.add({
        title: tm('silence.extendFailed'),
        description: err instanceof Error ? err.message : undefined,
        type: 'error',
      })
      return
    }
    try {
      await expire.mutateAsync(silence.id)
      toast.add({ title: tm('silence.extended'), type: 'success' })
    } catch (err) {
      toast.add({
        title: tm('silence.extendOldKept'),
        description: err instanceof Error ? err.message : undefined,
        type: 'error',
      })
    }
    setExtending(false)
  }

  return (
    <div className="flex flex-wrap items-center justify-end gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={extending || ending || expire.isPending}
        onClick={() => void extend()}
      >
        {tm('silence.extend')}
      </Button>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={expire.isPending || ending || extending}
        onClick={() => {
          setEnding(true)
          undoable({
            title: tm('silence.ended'),
            undoLabel: t('undo.action'),
            onCommit: () =>
              expire.mutate(silence.id, { onSettled: () => setEnding(false) }),
            onUndo: () => setEnding(false),
          })
        }}
      >
        {tm('silence.endNow')}
      </Button>
    </div>
  )
}

export function AlertSilencesPanel() {
  const [showExpired, setShowExpired] = useState(false)
  const { data, isLoading, error } = useSilences(showExpired)
  const silences = data ?? []
  const { t } = useTranslation('common')
  const { t: tm } = useTranslation('maintenance')
  const columns = useMemo<ResponsiveColumn<Silence>[]>(
    () => [
      {
        id: 'status',
        header: tm('silence.colStatus'),
        primary: true,
        cell: (s) => (
          <Badge
            variant={
              s.status === 'active'
                ? 'warning'
                : s.status === 'pending'
                  ? 'outline'
                  : 'muted'
            }
          >
            {tm(`silence.status.${s.status}`)}
          </Badge>
        ),
      },
      {
        id: 'matches',
        header: tm('silence.colMatches'),
        cell: (s) => (
          <span className="block text-sm break-words">
            {describeMatchers(s.matchers, tm)}
            {s.broad ? (
              <Badge variant="outline" className="ml-2">
                {tm('silence.broad')}
              </Badge>
            ) : null}
            {s.reason ? (
              <span className="block text-xs text-muted-foreground">
                {s.reason}
              </span>
            ) : null}
          </span>
        ),
      },
      {
        id: 'until',
        header: tm('silence.colUntil'),
        cell: (s) => (
          <span className="text-muted-foreground">
            {formatDateTime(new Date(s.ends_at))}
          </span>
        ),
      },
      {
        id: 'createdBy',
        header: tm('silence.colCreatedBy'),
        priority: 3,
        cell: (s) => (
          <span className="text-muted-foreground">
            {s.source === 'maintenance'
              ? tm('silence.createdByMaintenance')
              : s.source === 'window'
                ? tm('silence.createdByWindow')
                : s.created_by || '-'}
          </span>
        ),
      },
    ],
    [tm],
  )

  return (
    <section className="space-y-3" aria-label={tm('silence.sectionLabel')}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <label className="flex items-center gap-2 text-sm text-muted-foreground">
          <Checkbox
            checked={showExpired}
            onCheckedChange={(v) => {
              setShowExpired(v === true)
            }}
          />
          {tm('silence.showExpired')}
        </label>
        <CreateSilenceDialog />
      </div>
      {isLoading ? (
        <TableSkeleton columnCount={5} rowCount={3} />
      ) : error ? (
        <p className="text-sm text-destructive">{error.message}</p>
      ) : silences.length === 0 ? (
        <EmptyState
          icon={<BellOffGlassIcon className="size-6" />}
          title={tm('silence.emptyTitle')}
          description={tm('silence.emptyDescription')}
          action={<CreateSilenceDialog />}
        />
      ) : (
        <ResponsiveTable
          rows={silences}
          columns={columns}
          getRowId={(s) => s.id}
          ariaLabel={t('tableLabels.alertSilences')}
          renderActions={(s) => <SilenceActions silence={s} />}
        />
      )}
    </section>
  )
}
