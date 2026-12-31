import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { BrandTile } from '../BrandLogoBadge'
import { formatDateTime } from '@/lib/formatDate'
import { formatBytes } from '../../lib/format'
import {
  deviceConfigPath,
  useAckDeviceConfig,
  useAddDeviceConfig,
  useDeleteDeviceConfig,
  useDeviceConfigDiff,
  useDeviceConfigs,
  useDeviceConfigVersions,
  useRunDeviceConfig,
  useUpdateDeviceConfig,
  type DeviceConfigKind,
  type DeviceConfigSource,
  type NewDeviceConfig,
} from '../../queries/deviceConfigs'
import { LoadError } from '../LoadError'

const KIND_LABEL: Record<DeviceConfigKind, string> = {
  opnsense: 'OPNsense',
  mikrotik: 'MikroTik',
  openwrt: 'OpenWrt',
}
const KINDS = Object.keys(KIND_LABEL) as DeviceConfigKind[]

const EMPTY: NewDeviceConfig = {
  name: '',
  kind: 'opnsense',
  address: '',
  username: '',
  credential: '',
  fingerprint: '',
}

const onError = (e: Error) => {
  toast.add({ title: e.message, type: 'error' })
}

function SourceDialog({
  source,
  onClose,
}: Readonly<{ source?: DeviceConfigSource; onClose: () => void }>) {
  const { t } = useTranslation('deviceConfigs')
  const add = useAddDeviceConfig()
  const update = useUpdateDeviceConfig()
  const [form, setForm] = useState<NewDeviceConfig>(
    source
      ? {
          name: source.name,
          kind: source.kind,
          address: source.address,
          username: source.username ?? '',
          credential: '',
          fingerprint: source.fingerprint ?? '',
        }
      : EMPTY,
  )
  // An empty credential keeps the stored one, except for a new address.
  const needsCredential = !source || form.address.trim() !== source.address
  const ready =
    form.name &&
    form.address &&
    form.username &&
    (!needsCredential || form.credential !== '')
  const saving = add.isPending || update.isPending
  const error = add.error ?? update.error

  const field = (
    key: 'name' | 'address' | 'username' | 'credential' | 'fingerprint',
    type = 'text',
  ) => (
    <Field>
      <FieldLabel htmlFor={`devcfg-${key}`}>{t(key)}</FieldLabel>
      <Input
        id={`devcfg-${key}`}
        type={type}
        autoComplete="off"
        value={form[key]}
        onChange={(e) => {
          setForm((f) => ({ ...f, [key]: e.target.value }))
        }}
      />
    </Field>
  )

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={source ? t('editTitle') : t('add')}
    >
      <div className="space-y-4">
        <Field>
          <FieldLabel htmlFor="devcfg-kind">{t('kind')}</FieldLabel>
          <Select
            value={form.kind}
            disabled={source !== undefined}
            onValueChange={(v) => {
              setForm((f) => ({ ...f, kind: v as DeviceConfigKind }))
            }}
          >
            <SelectTrigger id="devcfg-kind">
              <SelectValue>{KIND_LABEL[form.kind]}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {KINDS.map((k) => (
                <SelectItem key={k} value={k}>
                  <BrandTile name={k} label={KIND_LABEL[k]} size="xs" />
                  {KIND_LABEL[k]}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        {field('name')}
        {field('address')}
        {field('username')}
        {field('credential', 'password')}
        {!needsCredential && (
          <p className="text-sm text-muted-foreground">{t('keepCredential')}</p>
        )}
        {field('fingerprint')}
        {error && (
          <p role="alert" className="text-sm break-all text-destructive">
            {error.message}
          </p>
        )}
      </div>
      <ModalFooter>
        <Button
          type="button"
          disabled={!ready || saving}
          onClick={() => {
            if (source) {
              update.mutate(
                { id: source.id, req: form },
                { onSuccess: onClose },
              )
              return
            }
            add.mutate(form, { onSuccess: onClose })
          }}
        >
          {t('save')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

function DeleteDialog({
  source,
  onClose,
}: Readonly<{ source: DeviceConfigSource; onClose: () => void }>) {
  const { t } = useTranslation('deviceConfigs')
  const remove = useDeleteDeviceConfig()
  const [confirm, setConfirm] = useState('')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      title={t('removeTitle')}
      subtitle={t('removeHint', { name: source.name })}
    >
      <Input
        aria-label={t('name')}
        autoComplete="off"
        value={confirm}
        onChange={(e) => {
          setConfirm(e.target.value)
        }}
      />
      <ModalFooter>
        <Button
          type="button"
          variant="destructive"
          disabled={confirm !== source.name || remove.isPending}
          onClick={() => {
            remove.mutate(
              { id: source.id, confirm },
              { onSuccess: onClose, onError },
            )
          }}
        >
          {t('remove')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

function Versions({ id }: Readonly<{ id: string }>) {
  const { t } = useTranslation('deviceConfigs')
  const versions = useDeviceConfigVersions(id)
  const [open, setOpen] = useState<string | null>(null)
  const diff = useDeviceConfigDiff(id, open)
  if (!versions.data && versions.error) {
    return (
      <LoadError
        error={versions.error}
        onRetry={() => void versions.refetch()}
      />
    )
  }
  return (
    <ul className="space-y-1 text-sm">
      {(versions.data ?? []).map((v) => (
        <li key={v.id}>
          <div className="flex flex-wrap items-center gap-3">
            <span>{formatDateTime(v.created_at)}</span>
            <span className="text-muted-foreground">
              {formatBytes(v.size_bytes)}
            </span>
            <button
              type="button"
              className="underline"
              aria-expanded={open === v.id}
              onClick={() => {
                setOpen(open === v.id ? null : v.id)
              }}
            >
              {t('diff')}
            </button>
            <a
              className="underline"
              href={`${deviceConfigPath(id)}/versions/${encodeURIComponent(v.id)}`}
              download
            >
              {t('download')}
            </a>
          </div>
          {open === v.id && diff.error && (
            <p role="alert" className="text-destructive">
              {diff.error.message}
            </p>
          )}
          {open === v.id && diff.data && (
            <pre className="mt-1 max-h-72 overflow-auto rounded bg-muted p-2 font-mono text-xs">
              {diff.data.length === 0
                ? t('noDiff')
                : diff.data.map((l) => `${l.op} ${l.text}`).join('\n')}
            </pre>
          )}
        </li>
      ))}
    </ul>
  )
}

function SourceRow({ source }: Readonly<{ source: DeviceConfigSource }>) {
  const { t } = useTranslation('deviceConfigs')
  const run = useRunDeviceConfig()
  const ack = useAckDeviceConfig()
  const [history, setHistory] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [editing, setEditing] = useState(false)
  return (
    <li className="space-y-2 rounded-md border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <BrandTile
          name={source.kind}
          label={KIND_LABEL[source.kind]}
          size="xs"
        />
        <span className="font-medium">{source.name}</span>
        <span className="text-sm text-muted-foreground">{source.address}</span>
        {source.change_unread && <Badge>{t('changed')}</Badge>}
        <span className="ml-auto text-sm text-muted-foreground">
          {source.last_run_at
            ? t('lastRun', { when: formatDateTime(source.last_run_at) })
            : t('never')}
        </span>
      </div>
      {source.last_error && (
        <p className="text-sm break-all text-destructive">
          {source.last_error}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          disabled={run.isPending}
          onClick={() => {
            run.mutate(source.id, {
              onSuccess: (out) =>
                toast.add({
                  title: t(out.changed ? 'ran' : 'unchanged'),
                  type: 'success',
                }),
              onError,
            })
          }}
        >
          {t('run')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-expanded={history}
          onClick={() => {
            setHistory(!history)
          }}
        >
          {t('history')}
        </Button>
        {source.change_unread && (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              ack.mutate(source.id, { onError })
            }}
          >
            {t('ack')}
          </Button>
        )}
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            setEditing(true)
          }}
        >
          {t('edit')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            setRemoving(true)
          }}
        >
          {t('remove')}
        </Button>
      </div>
      {history && <Versions id={source.id} />}
      {editing && (
        <SourceDialog
          source={source}
          onClose={() => {
            setEditing(false)
          }}
        />
      )}
      {removing && (
        <DeleteDialog
          source={source}
          onClose={() => {
            setRemoving(false)
          }}
        />
      )}
    </li>
  )
}

export function DeviceConfigBackups() {
  const { t } = useTranslation('deviceConfigs')
  const sources = useDeviceConfigs()
  const [adding, setAdding] = useState(false)
  // 501 (no master key) and 403 hide the card instead of showing a dead form.
  if (!sources.data) return null
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between gap-2">
        <CardTitle>{t('title')}</CardTitle>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            setAdding(true)
          }}
        >
          {t('add')}
        </Button>
      </CardHeader>
      <CardContent>
        {sources.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : (
          <ul className="space-y-2">
            {sources.data.map((s) => (
              <SourceRow key={s.id} source={s} />
            ))}
          </ul>
        )}
      </CardContent>
      {adding ? <SourceDialog onClose={() => setAdding(false)} /> : null}
    </Card>
  )
}

// ref: d0266b6ec246
