import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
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
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import {
  useProbeExternalDatabase,
  useTestExternalDatabase,
  useUpdateExternalDatabase,
} from '../queries/externalDatabases'
import type {
  ExternalDatabase,
  ExternalDatabaseRequest,
  ExternalTlsMode,
} from '../types/externalDatabase'

const TLS_LABELS = {
  disable: 'external.connect.fields.tlsDisable',
  prefer: 'external.connect.fields.tlsPrefer',
  require: 'external.connect.fields.tlsRequire',
  'verify-ca': 'external.connect.fields.tlsVerifyCa',
  'verify-full': 'external.connect.fields.tlsVerifyFull',
} as const

function EditForm({
  db,
  onClose,
}: {
  db: ExternalDatabase
  onClose: () => void
}) {
  const { t } = useTranslation('databases')
  const id = useId()
  const [host, setHost] = useState(db.host)
  const [port, setPort] = useState(String(db.port))
  const [username, setUsername] = useState(db.username ?? '')
  const [password, setPassword] = useState('')
  const [database, setDatabase] = useState(db.database ?? '')
  const [tls, setTls] = useState<ExternalTlsMode>(db.tls_mode)
  const test = useTestExternalDatabase()
  const update = useUpdateExternalDatabase()
  const probe = useProbeExternalDatabase()

  const request: ExternalDatabaseRequest = {
    engine: db.engine,
    host: host.trim(),
    port: Number(port),
    username: username.trim(),
    password,
    database: database.trim(),
    tls_mode: tls,
    network: db.network,
    node_id: db.node_id,
  }
  // The stored password is never sent back, so a real test needs it typed again.
  const ready =
    request.host !== '' &&
    Number(port) > 0 &&
    (!db.has_password || password !== '')
  const passed =
    test.data?.status === 'reachable' || test.data?.status === 'slow'

  const edited = (set: (value: string) => void) => (value: string) => {
    set(value)
    test.reset()
    update.reset()
  }

  const field = (
    key: string,
    label: string,
    value: string,
    set: (value: string) => void,
    type = 'text',
  ) => (
    <div className="grid gap-1.5">
      <Label htmlFor={`${id}-${key}`}>{label}</Label>
      <Input
        id={`${id}-${key}`}
        type={type}
        value={value}
        autoComplete={type === 'password' ? 'new-password' : 'off'}
        spellCheck={false}
        onChange={(e) => {
          edited(set)(e.target.value)
        }}
      />
    </div>
  )

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!passed) return
        update.mutate(
          { name: db.name, request },
          {
            onSuccess: () => {
              probe.mutate(db.name)
              toast.add({
                title: t('external.edit.toast', { name: db.name }),
                type: 'success',
              })
              onClose()
            },
          },
        )
      }}
    >
      <ModalHeader>
        <DialogTitle>{t('external.edit.title', { name: db.name })}</DialogTitle>
        <DialogDescription>{t('external.edit.description')}</DialogDescription>
      </ModalHeader>
      <div className="grid gap-3 sm:grid-cols-2">
        {field('host', t('external.connect.fields.host'), host, setHost)}
        {field(
          'port',
          t('external.connect.fields.port'),
          port,
          setPort,
          'number',
        )}
        {field(
          'user',
          t('external.connect.fields.user'),
          username,
          setUsername,
        )}
        {field(
          'password',
          t('external.connect.fields.password'),
          password,
          setPassword,
          'password',
        )}
        {field(
          'database',
          t('external.connect.fields.database'),
          database,
          setDatabase,
        )}
        <div className="grid gap-1.5">
          <Label htmlFor={`${id}-tls`}>
            {t('external.connect.fields.tls')}
          </Label>
          <NativeSelect
            id={`${id}-tls`}
            value={tls}
            onChange={(e) => {
              edited((v) => {
                setTls(v as ExternalTlsMode)
              })(e.target.value)
            }}
          >
            {(Object.keys(TLS_LABELS) as ExternalTlsMode[]).map((mode) => (
              <option key={mode} value={mode}>
                {t(TLS_LABELS[mode])}
              </option>
            ))}
          </NativeSelect>
        </div>
      </div>
      {db.has_password ? (
        <p className="text-xs text-muted-foreground">
          {t('external.edit.passwordAgain')}
        </p>
      ) : null}
      {test.data ? (
        <p
          className={
            passed
              ? 'text-sm text-muted-foreground'
              : 'text-sm text-destructive'
          }
          role="status"
        >
          {t(`external.health.${test.data.status}`)}
          {test.data.reason ? (
            <span className="mt-1 block font-mono text-xs break-words">
              {test.data.reason}
            </span>
          ) : null}
        </p>
      ) : null}
      {test.isError || update.isError ? (
        <p className="text-sm text-destructive" role="alert">
          {(test.error ?? update.error)?.message}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('external.connect.cancel')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={!ready || test.isPending}
          onClick={() => {
            update.reset()
            test.mutate(request)
          }}
        >
          {test.isPending
            ? t('external.connect.test.running')
            : t('external.connect.test.button')}
        </Button>
        <Button
          type="submit"
          writeAction
          disabled={!passed || update.isPending}
        >
          {update.isPending
            ? t('external.edit.saving')
            : t('external.edit.save')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export function EditExternalDatabaseDialog({ db }: { db: ExternalDatabase }) {
  const { t } = useTranslation('databases')
  const [open, setOpen] = useState(false)

  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger render={<Button variant="outline" size="sm" />}>
          {t('external.edit.trigger')}
        </DialogTrigger>
      }
    >
      {open ? (
        <EditForm
          db={db}
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : null}
    </ModalShell>
  )
}

// ref: bdcbad10a266
