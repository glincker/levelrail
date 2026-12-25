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
  type IncidentImpact,
  type IncidentKind,
  type StatusIncident,
} from '../queries/statusPage'
import { formatDateTime } from '@/lib/formatDate'
import { StatusTemplateBar } from './StatusTemplateBar'

const IMPACTS: IncidentImpact[] = ['none', 'minor', 'major', 'critical']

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
      {create.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}
      <Button type="submit" size="sm" disabled={create.isPending}>
        <CirclePlusGlassIcon className="size-5" aria-hidden="true" />
        {t('incidents.publish')}
      </Button>
    </form>
  )
}

function IncidentCard({ incident }: { incident: StatusIncident }) {
  const { t } = useTranslation('statusPage')
  const [status, setStatus] = useState(
    INCIDENT_STATUSES[incident.kind][
      Math.min(1, INCIDENT_STATUSES[incident.kind].length - 1)
    ] ?? '',
  )
  const [body, setBody] = useState('')
  const post = usePostStatusUpdate()
  const del = useDeleteStatusIncident()
  const [removing, setRemoving] = useState<string | null>(null)
  const closed =
    incident.status === 'resolved' || incident.status === 'completed'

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
          post.mutate(
            { id: incident.id, update: { status, body: body.trim() } },
            {
              onSuccess: () => {
                setBody('')
                toast.add({ title: t('incidents.posted'), type: 'success' })
              },
            },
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
          del.mutate(removing, {
            onSuccess: () => {
              setRemoving(null)
            },
          })
        }}
      />
    </article>
  )
}

export function StatusIncidentsPanel() {
  const { t } = useTranslation('statusPage')
  const { data, isLoading, error } = useStatusIncidents()
  return (
    <div className="space-y-4">
      <CreateIncidentForm />
      {isLoading ? (
        <ListSkeleton rows={3} />
      ) : error ? (
        <p className="text-sm text-destructive">{error.message}</p>
      ) : (data ?? []).length === 0 ? (
        <EmptyState
          compact
          icon={<InboxGlassIcon className="size-5" />}
          title={t('incidents.empty')}
        />
      ) : (
        (data ?? []).map((i) => <IncidentCard key={i.id} incident={i} />)
      )}
    </div>
  )
}
