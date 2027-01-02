import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CirclePlusGlassIcon, InboxGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import {
  INCIDENT_STATUSES,
  useCreateStatusIncident,
  useDeleteStatusIncident,
  usePostStatusUpdate,
  useStatusComponents,
  useStatusIncidents,
  useStatusSubPages,
  type IncidentImpact,
  type IncidentKind,
  type StatusIncident,
} from '../queries/statusPage'
import {
  useCreateSilence,
  useExpireSilence,
  useSilences,
} from '../queries/alertNoise'
import { formatDateTime } from '@/lib/formatDate'
import { LoadError } from './LoadError'
import { StatusNotifyNote } from './StatusNotifyNote'
import { StatusTemplateBar } from './StatusTemplateBar'

const IMPACTS: IncidentImpact[] = ['none', 'minor', 'major', 'critical']

// Stored on the silence, so it stays untranslated to be matched again later.
const muteReason = (title: string) => `Status page maintenance: ${title}`

function CreateIncidentForm() {
  const { t } = useTranslation('statusPage')
  const [kind, setKind] = useState<IncidentKind>('incident')
  const [title, setTitle] = useState('')
  const [impact, setImpact] = useState<IncidentImpact>('minor')
  const [body, setBody] = useState('')
  const [starts, setStarts] = useState('')
  const [ends, setEnds] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [status, setStatus] = useState('')
  const { data: components } = useStatusComponents()
  const create = useCreateStatusIncident()
  const { data: pages } = useStatusSubPages()
  // The title and messages show on every page a picked component is on.
  const spansPages =
    new Set(
      picked.map(
        (id) =>
          (Array.isArray(pages) ? pages : []).find((p) =>
            p.component_ids?.includes(id),
          )?.id ?? '',
      ),
    ).size > 1
  const silence = useCreateSilence()
  const [mute, setMute] = useState(true)
  // An empty app list would silence everything, so only picked apps are muted.
  const mutable = (components ?? []).filter(
    (c) => c.kind === 'app' && c.id !== undefined && picked.includes(c.id),
  )

  function muteAlerts() {
    if (kind !== 'maintenance' || !mute || mutable.length === 0) return
    if (!starts || !ends) return
    silence.mutate(
      {
        matchers: { apps: mutable.map((c) => c.target) },
        starts_at: new Date(starts).toISOString(),
        ends_at: new Date(ends).toISOString(),
        reason: muteReason(title.trim()),
      },
      {
        onError: (e) => {
          toast.add({
            title: t('incidents.muteFailed', { message: e.message }),
            type: 'error',
          })
        },
      },
    )
  }

  function reset() {
    setTitle('')
    setBody('')
    setStarts('')
    setEnds('')
    setPicked([])
    setStatus('')
  }

  return (
    <form
      className="space-y-3 rounded-lg border border-border p-4"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate(
          {
            kind,
            title: title.trim(),
            status: kind === 'incident' ? status : '',
            impact: kind === 'maintenance' ? 'none' : impact,
            component_ids: picked,
            body: body.trim() || undefined,
            starts_at: starts ? new Date(starts).toISOString() : undefined,
            ends_at: ends ? new Date(ends).toISOString() : undefined,
          },
          {
            onSuccess: () => {
              muteAlerts()
              reset()
              toast.add({ title: t('incidents.published'), type: 'success' })
            },
          },
        )
      }}
    >
      {kind === 'incident' ? (
        <StatusTemplateBar
          draft={{ title, status, impact, body }}
          onApply={(tpl) => {
            setTitle(tpl.title)
            setStatus(tpl.status)
            setImpact(tpl.impact)
            setBody(tpl.body)
          }}
        />
      ) : null}
      <div className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="si-kind">{t('incidents.type')}</FieldLabel>
          <Select
            value={kind}
            onValueChange={(v) => {
              setKind(v as IncidentKind)
            }}
          >
            <SelectTrigger id="si-kind" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="incident">
                {t('incidents.typeIncident')}
              </SelectItem>
              <SelectItem value="maintenance">
                {t('incidents.typeMaintenance')}
              </SelectItem>
            </SelectContent>
          </Select>
        </Field>
        {kind === 'incident' ? (
          <Field>
            <FieldLabel htmlFor="si-impact">{t('incidents.impact')}</FieldLabel>
            <Select
              value={impact}
              onValueChange={(v) => {
                setImpact(v as IncidentImpact)
              }}
            >
              <SelectTrigger id="si-impact" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {IMPACTS.map((i) => (
                  <SelectItem key={i} value={i}>
                    {t(`incidents.impacts.${i}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        ) : (
          <div className="grid grid-cols-2 gap-3">
            <Field>
              <FieldLabel htmlFor="si-starts">
                {t('incidents.starts')}
              </FieldLabel>
              <Input
                id="si-starts"
                type="datetime-local"
                value={starts}
                onChange={(e) => {
                  setStarts(e.target.value)
                }}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="si-ends">{t('incidents.ends')}</FieldLabel>
              <Input
                id="si-ends"
                type="datetime-local"
                value={ends}
                onChange={(e) => {
                  setEnds(e.target.value)
                }}
              />
            </Field>
          </div>
        )}
      </div>
      <Field>
        <FieldLabel htmlFor="si-title">{t('incidents.title')}</FieldLabel>
        <Input
          id="si-title"
          value={title}
          onChange={(e) => {
            setTitle(e.target.value)
          }}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor="si-body">{t('incidents.message')}</FieldLabel>
        <Textarea
          id="si-body"
          rows={3}
          value={body}
          onChange={(e) => {
            setBody(e.target.value)
          }}
        />
        <FieldDescription>{t('incidents.messageHint')}</FieldDescription>
      </Field>
      {components && components.length > 0 ? (
        <fieldset className="flex flex-wrap gap-4">
          <legend className="mb-1 text-sm font-medium">
            {t('incidents.affected')}
          </legend>
          {components.map((c) => (
            <label key={c.id} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={c.id !== undefined && picked.includes(c.id)}
                onCheckedChange={(checked) => {
                  const id = c.id
                  if (!id) return
                  setPicked((cur) =>
                    checked ? [...cur, id] : cur.filter((x) => x !== id),
                  )
                }}
              />
              {c.display_name}
            </label>
          ))}
        </fieldset>
      ) : null}
      {spansPages ? (
        <p role="status" className="text-sm text-tone-warning">
          {t('incidents.spansPages')}
        </p>
      ) : null}
      {create.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}
      {kind === 'maintenance' && mutable.length > 0 ? (
        <label className="flex items-center gap-2 text-sm">
          <Checkbox
            checked={mute}
            onCheckedChange={(checked) => {
              setMute(Boolean(checked))
            }}
          />
          {t('incidents.muteAlerts', {
            names: mutable.map((c) => c.display_name).join(', '),
          })}
        </label>
      ) : null}
      <StatusNotifyNote maintenance={kind === 'maintenance'} mails />
      <Button type="submit" size="sm" disabled={create.isPending}>
        <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
        {t('incidents.publish')}
      </Button>
    </form>
  )
}

const isClosed = (i: StatusIncident) =>
  i.status === 'resolved' || i.status === 'completed'

function IncidentCard({ incident }: { incident: StatusIncident }) {
  const { t } = useTranslation('statusPage')
  // Follows the incident until chosen, so a plain update never moves its status.
  const [chosen, setStatus] = useState<string | null>(null)
  const status = chosen ?? incident.status
  const [body, setBody] = useState('')
  const post = usePostStatusUpdate()
  const del = useDeleteStatusIncident()
  const { data: components } = useStatusComponents()
  const affected = (components ?? [])
    .filter((c) => c.id !== undefined && incident.component_ids?.includes(c.id))
    .map((c) => c.display_name)
  const [removing, setRemoving] = useState<string | null>(null)
  const closed = isClosed(incident)
  const { data: silences } = useSilences(false)
  const expire = useExpireSilence()

  // Ending or deleting the maintenance early turns its alerts back on.
  function unmute() {
    const end = incident.ends_at
    if (incident.kind !== 'maintenance' || !end) return
    for (const s of Array.isArray(silences) ? silences : []) {
      if (
        s.reason === muteReason(incident.title) &&
        Date.parse(s.ends_at) === Date.parse(end)
      ) {
        expire.mutate(s.id)
      }
    }
  }

  return (
    <article className="space-y-2 rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold text-foreground">
          {incident.title}
        </h3>
        <div className="flex items-center gap-2">
          <Badge variant="outline">
            {t(`incidents.kinds.${incident.kind}`)}
          </Badge>
          <Badge variant={closed ? 'success' : 'warning'}>
            {t(`incidents.states.${incident.status}`, {
              defaultValue: incident.status.replace('_', ' '),
            })}
          </Badge>
        </div>
      </div>
      {incident.kind === 'maintenance' &&
      incident.starts_at &&
      incident.ends_at ? (
        <p className="text-xs text-foreground">
          {t('incidents.window', {
            start: formatDateTime(new Date(incident.starts_at)),
            end: formatDateTime(new Date(incident.ends_at)),
          })}
        </p>
      ) : null}
      {affected.length > 0 ? (
        <p className="text-xs break-words text-muted-foreground">
          {t('incidents.affectedList', { names: affected.join(', ') })}
        </p>
      ) : null}
      <ul className="space-y-1 text-xs text-muted-foreground">
        {(incident.updates ?? []).map((u, i) => (
          <li key={i}>
            <span className="font-medium">
              {t(`incidents.states.${u.status}`, {
                defaultValue: u.status.replace('_', ' '),
              })}
            </span>
            {u.created_at ? ` (${formatDateTime(new Date(u.created_at))})` : ''}
            : {u.body}
          </li>
        ))}
      </ul>
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (!incident.id) return
          // Not mutate callbacks: a closed card remounts under past announcements.
          void post
            .mutateAsync({
              id: incident.id,
              update: { status, body: body.trim() },
            })
            .then(
              () => {
                if (status === 'completed') unmute()
                setBody('')
                setStatus(null)
                toast.add({ title: t('incidents.posted'), type: 'success' })
              },
              // Shown under the form from post.error.
              () => undefined,
            )
        }}
      >
        <Select
          value={status}
          onValueChange={(v) => {
            if (v) setStatus(v)
          }}
        >
          <SelectTrigger
            className="w-40"
            aria-label={t('incidents.updateStatus')}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {INCIDENT_STATUSES[incident.kind].map((s) => (
              <SelectItem key={s} value={s}>
                {t(`incidents.states.${s}`, { defaultValue: s })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Input
          className="min-w-48 flex-1"
          aria-label={t('incidents.updateMessage')}
          placeholder={t('incidents.postPlaceholder')}
          value={body}
          onChange={(e) => {
            setBody(e.target.value)
          }}
        />
        <Button
          type="submit"
          size="sm"
          disabled={post.isPending || !body.trim()}
        >
          {t('incidents.postUpdate')}
        </Button>
        <Button
          type="button"
          variant="destructive"
          size="sm"
          disabled={del.isPending}
          onClick={() => {
            if (incident.id) setRemoving(incident.id)
          }}
        >
          {t('incidents.delete')}
        </Button>
        <StatusNotifyNote
          maintenance={incident.kind === 'maintenance'}
          mails={status === 'resolved' && !closed}
        />
      </form>
      {post.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {post.error.message}
        </p>
      ) : null}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRemoving(null)
            del.reset()
          }
        }}
        title={t('incidents.confirmTitle', { name: incident.title })}
        description={t('incidents.confirmBody')}
        confirmLabel={t('incidents.delete')}
        tone="destructive"
        pending={del.isPending}
        error={del.isError ? del.error.message : null}
        onConfirm={() => {
          if (!removing) return
          void del.mutateAsync(removing).then(
            () => {
              unmute()
              setRemoving(null)
            },
            () => undefined,
          )
        }}
      />
    </article>
  )
}

export function StatusIncidentsPanel() {
  const { t } = useTranslation('statusPage')
  const { data, isLoading, error, refetch } = useStatusIncidents()
  const open = (data ?? []).filter((i) => !isClosed(i))
  const past = (data ?? []).filter(isClosed)
  return (
    <div className="space-y-4">
      <CreateIncidentForm />
      {isLoading ? (
        <ListSkeleton rows={3} />
      ) : error ? (
        <LoadError
          error={error}
          onRetry={() => {
            void refetch()
          }}
        />
      ) : (data ?? []).length === 0 ? (
        <EmptyState
          compact
          icon={<InboxGlassIcon className="size-5" />}
          title={t('incidents.empty')}
        />
      ) : (
        <>
          {open.map((i) => (
            <IncidentCard key={i.id} incident={i} />
          ))}
          {past.length > 0 ? (
            <section className="space-y-4">
              <h3 className="text-sm text-muted-foreground">
                {t('incidents.past', { total: past.length })}
              </h3>
              {past.map((i) => (
                <IncidentCard key={i.id} incident={i} />
              ))}
            </section>
          ) : null}
        </>
      )}
    </div>
  )
}
