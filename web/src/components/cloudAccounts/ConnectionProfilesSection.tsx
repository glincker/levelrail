import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useTextFilePick } from '../../hooks/useTextFilePick'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { useCloudAccountActions } from '../../hooks/useCloudAccountActions'
import { useIsRoot } from '../../hooks/useIsRoot'
import { LoadError } from '../LoadError'
import { NodeHandoffDialog } from './NodeHandoffDialog'
import {
  useConnectionProfiles,
  useCreateConnectionProfile,
  useDeleteConnectionProfile,
  useExportConnectionProfiles,
  useImportConnectionProfiles,
  useRemoveTrustedInstance,
  useSealedExport,
  useTrustedInstances,
} from '../../queries/connectionProfiles'
import { useNodeListOptional } from '../../queries/nodes'
import type {
  ConnectionProfile,
  ProfileImportResult,
} from '../../types/connectionProfiles'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { downloadContent } from '../../lib/download'

const PROVIDERS = ['ssh', 'hostinger', 'oracle', 'aws'] as const
const SEALED_MARK = '-----BEGIN AGE'

function HeldBy({ p }: Readonly<{ p: ConnectionProfile }>) {
  const { t } = useTranslation('cloudAccounts')
  if (p.heldBy === 'this') {
    return <Badge variant="success">{t('profiles.heldThis')}</Badge>
  }
  if (p.heldBy === 'remote') {
    return (
      <Badge variant="info" title={p.holder}>
        {t('profiles.heldRemote', { key: p.holder?.slice(0, 8) ?? '' })}
      </Badge>
    )
  }
  return <span className="text-xs text-muted-foreground">-</span>
}

function CreateForm({ onDone }: Readonly<{ onDone: () => void }>) {
  const { t } = useTranslation('cloudAccounts')
  const nodes = useNodeListOptional()
  const create = useCreateConnectionProfile()
  const [name, setName] = useState('')
  const [host, setHost] = useState('')
  const [provider, setProvider] = useState<string>('ssh')
  const [credential, setCredential] = useState('')

  function prefill(id: string) {
    const n = nodes.data?.find((x) => x.id === id)
    if (!n) return
    setName(n.name)
    setHost((n.address ?? '').replace(/:\d+$/, ''))
  }

  return (
    <form
      className="flex flex-wrap items-end gap-2 rounded-lg border border-border p-3"
      onSubmit={(e) => {
        e.preventDefault()
        create.mutate(
          {
            name: name.trim(),
            host: host.trim() || undefined,
            provider,
            credentialName: credential.trim() || undefined,
          },
          { onSuccess: onDone },
        )
      }}
    >
      {nodes.data && nodes.data.length > 0 ? (
        <Field className="w-44">
          <FieldLabel>{t('profiles.fromNode')}</FieldLabel>
          <NativeSelect
            defaultValue=""
            onChange={(e) => {
              prefill(e.target.value)
            }}
          >
            <option value="">{t('profiles.fromNodeNone')}</option>
            {nodes.data.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </NativeSelect>
        </Field>
      ) : null}
      <Field className="w-40">
        <FieldLabel>{t('profiles.name')}</FieldLabel>
        <Input
          value={name}
          onChange={(e) => {
            setName(e.target.value)
          }}
          autoComplete="off"
        />
      </Field>
      <Field className="w-44">
        <FieldLabel>{t('profiles.host')}</FieldLabel>
        <Input
          value={host}
          onChange={(e) => {
            setHost(e.target.value)
          }}
          className="font-mono"
          autoComplete="off"
        />
      </Field>
      <Field className="w-32">
        <FieldLabel>{t('profiles.provider')}</FieldLabel>
        <NativeSelect
          value={provider}
          onChange={(e) => {
            setProvider(e.target.value)
          }}
        >
          {PROVIDERS.map((p) => (
            <option key={p} value={p}>
              {t(`providers.${p}`, { defaultValue: p })}
            </option>
          ))}
        </NativeSelect>
      </Field>
      <Field className="w-44">
        <FieldLabel>{t('profiles.credential')}</FieldLabel>
        <Input
          value={credential}
          onChange={(e) => {
            setCredential(e.target.value)
          }}
          placeholder={t('profiles.credentialHint')}
          autoComplete="off"
        />
      </Field>
      <Button
        type="submit"
        size="sm"
        disabled={create.isPending || name.trim() === ''}
      >
        {t('profiles.create')}
      </Button>
      {create.isError ? (
        <p role="alert" className="basis-full text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}
    </form>
  )
}

function SignatureNote({ r }: Readonly<{ r: ProfileImportResult }>) {
  const { t } = useTranslation('cloudAccounts')
  return (
    <Alert variant={r.signature.status === 'untrusted' ? 'warning' : 'default'}>
      <AlertDescription className="space-y-1">
        <p>{t(`profiles.signature.${r.signature.status}`)}</p>
        <p className="font-mono text-xs break-all">
          {t('profiles.signer', {
            key: r.signature.keyId,
            fingerprint: r.signature.fingerprint ?? '',
          })}
        </p>
        {r.imported ? (
          <p className="text-xs">
            {t('profiles.importDone', {
              created: r.created.length,
              updated: r.updated.length,
              skipped: r.skipped.length,
            })}
          </p>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}

function ImportDialog({
  open,
  onOpenChange,
}: Readonly<{ open: boolean; onOpenChange: (open: boolean) => void }>) {
  const { t } = useTranslation('cloudAccounts')
  const imp = useImportConnectionProfiles()
  const [text, setText] = useState('')
  const [passphrase, setPassphrase] = useState('')
  const [overwrite, setOverwrite] = useState(false)
  const sealed = text.trim().startsWith(SEALED_MARK)
  const result = imp.data

  function run(trustKeyId?: string) {
    let input
    if (sealed) {
      input = { sealed: text.trim(), passphrase }
    } else {
      try {
        input = { bundle: JSON.parse(text) as unknown }
      } catch {
        return
      }
    }
    imp.mutate({ ...input, overwrite, trustKeyId })
  }

  const picker = useTextFilePick()

  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('profiles.importTitle')}</DialogTitle>
          <DialogDescription>{t('profiles.importHelp')}</DialogDescription>
        </ModalHeader>
        <Textarea
          aria-label={t('profiles.importLabel')}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
          }}
          className="font-mono text-xs"
        />
        <input
          type="file"
          aria-label={t('profiles.importFile')}
          className="text-xs"
          onChange={(e) => {
            void picker.read(e.target.files?.[0]).then((next) => {
              if (next !== null) setText(next)
            })
          }}
        />
        {picker.error ? (
          <p role="alert" className="text-sm text-destructive">
            {picker.error}
          </p>
        ) : null}
        {sealed ? (
          <Field>
            <FieldLabel>{t('profiles.passphrase')}</FieldLabel>
            <Input
              type="password"
              value={passphrase}
              onChange={(e) => {
                setPassphrase(e.target.value)
              }}
              autoComplete="off"
            />
          </Field>
        ) : null}
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            checked={overwrite}
            onChange={(e) => {
              setOverwrite(e.target.checked)
            }}
          />
          {t('profiles.overwrite')}
        </label>
        {imp.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {imp.error.message}
          </p>
        ) : null}
        {result ? <SignatureNote r={result} /> : null}
        <div className="flex flex-wrap justify-end gap-2">
          {result &&
          !result.imported &&
          result.signature.status === 'untrusted' ? (
            <Button
              size="sm"
              disabled={imp.isPending}
              onClick={() => {
                run(result.signature.keyId)
              }}
            >
              {t('profiles.trustAndImport')}
            </Button>
          ) : (
            <Button
              size="sm"
              disabled={imp.isPending || text.trim() === ''}
              onClick={() => {
                run()
              }}
            >
              {t('profiles.import')}
            </Button>
          )}
        </div>
      </div>
    </ModalShell>
  )
}

function SealedDialog({
  open,
  onOpenChange,
}: Readonly<{ open: boolean; onOpenChange: (open: boolean) => void }>) {
  const { t } = useTranslation('cloudAccounts')
  const sealed = useSealedExport()
  const [passphrase, setPassphrase] = useState('')
  const [password, setPassword] = useState('')
  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('profiles.sealedTitle')}</DialogTitle>
          <DialogDescription>{t('profiles.sealedHelp')}</DialogDescription>
        </ModalHeader>
        <form
          className="space-y-2"
          onSubmit={(e) => {
            e.preventDefault()
            sealed.mutate(
              { passphrase, password },
              {
                onSuccess: (r) => {
                  downloadContent('connection-profiles.sealed', r.sealed)
                  setPassphrase('')
                  setPassword('')
                  onOpenChange(false)
                },
              },
            )
          }}
        >
          <Field>
            <FieldLabel>{t('profiles.passphrase')}</FieldLabel>
            <Input
              type="password"
              value={passphrase}
              onChange={(e) => {
                setPassphrase(e.target.value)
              }}
              autoComplete="new-password"
            />
          </Field>
          <Field>
            <FieldLabel>{t('profiles.yourPassword')}</FieldLabel>
            <Input
              type="password"
              value={password}
              onChange={(e) => {
                setPassword(e.target.value)
              }}
              autoComplete="current-password"
            />
          </Field>
          {sealed.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {sealed.error.message}
            </p>
          ) : null}
          <Button
            type="submit"
            size="sm"
            disabled={sealed.isPending || passphrase === '' || password === ''}
          >
            {t('profiles.sealedExport')}
          </Button>
        </form>
      </div>
    </ModalShell>
  )
}

function TrustedList() {
  const { t } = useTranslation('cloudAccounts')
  const list = useTrustedInstances(true)
  const remove = useRemoveTrustedInstance()
  const rows = list.data?.trusted ?? []
  return (
    <div className="space-y-1 text-sm">
      <h3 className="font-medium">{t('profiles.trustedTitle')}</h3>
      {list.data?.self ? (
        <p className="font-mono text-xs text-muted-foreground">
          {t('profiles.thisInstance', { key: list.data.self.keyId })}
        </p>
      ) : null}
      {list.isError ? (
        <LoadError
          error={list.error}
          onRetry={() => {
            void list.refetch()
          }}
        />
      ) : rows.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('profiles.trustedEmpty')}
        </p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {rows.map((r) => (
            <li
              key={r.keyId}
              className="flex flex-wrap items-center gap-x-3 px-3 py-1.5"
            >
              <span className="font-mono text-xs">{r.keyId}</span>
              <TruncatedText
                as="span"
                text={r.label}
                className="min-w-0 flex-1 truncate text-xs text-muted-foreground"
              />
              <ConfirmAction
                trigger={(open) => (
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={remove.isPending}
                    onClick={open}
                  >
                    {t('profiles.untrust')}
                  </Button>
                )}
                title={t('profiles.untrustTitle', { key: r.keyId })}
                consequences={[t('profiles.untrustConsequence')]}
                confirmLabel={t('profiles.untrust')}
                pending={remove.isPending}
                onConfirm={(close) => {
                  remove.mutate(r.keyId, {
                    onSuccess: () => {
                      toast.add({
                        title: t('profiles.untrusted'),
                        type: 'success',
                      })
                      close()
                    },
                  })
                }}
              />
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

export function ConnectionProfilesSection() {
  const { t } = useTranslation('cloudAccounts')
  const actions = useCloudAccountActions()
  const list = useConnectionProfiles()
  const exportAll = useExportConnectionProfiles()
  const del = useDeleteConnectionProfile()
  const [creating, setCreating] = useState(false)
  const [importing, setImporting] = useState(false)
  const [sealing, setSealing] = useState(false)
  const [showTrusted, setShowTrusted] = useState(false)
  const profiles = list.data ?? []
  const canWrite = actions.create
  const isRoot = useIsRoot()
  const [claiming, setClaiming] = useState<ConnectionProfile | null>(null)

  return (
    <section aria-labelledby="connection-profiles-title" className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="connection-profiles-title" className="text-base font-medium">
          {t('profiles.title')}
        </h2>
        {canWrite ? (
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                setCreating((v) => !v)
              }}
            >
              {t('profiles.add')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={exportAll.isPending || profiles.length === 0}
              onClick={() => {
                exportAll.mutate(undefined, {
                  onSuccess: (b) => {
                    downloadContent(
                      'connection-profiles.json',
                      JSON.stringify(b, null, 2),
                    )
                  },
                })
              }}
            >
              {t('profiles.export')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={profiles.length === 0}
              onClick={() => {
                setSealing(true)
              }}
            >
              {t('profiles.exportSealed')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                setImporting(true)
              }}
            >
              {t('profiles.import')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              aria-pressed={showTrusted}
              onClick={() => {
                setShowTrusted((v) => !v)
              }}
            >
              {t('profiles.trustedToggle')}
            </Button>
          </div>
        ) : null}
      </div>
      {exportAll.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {exportAll.error.message}
        </p>
      ) : null}
      {creating && canWrite ? (
        <CreateForm
          onDone={() => {
            setCreating(false)
          }}
        />
      ) : null}
      {list.isPending ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('profiles.loading')}
        </p>
      ) : list.isError ? (
        <LoadError
          error={list.error}
          onRetry={() => {
            void list.refetch()
          }}
        />
      ) : profiles.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('profiles.empty')}</p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {profiles.map((p) => (
            <li
              key={p.id}
              className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2"
            >
              <TruncatedText
                as="span"
                text={p.name}
                className="min-w-0 flex-1 truncate text-sm font-medium"
              />
              <span className="text-xs text-muted-foreground">
                {t(`providers.${p.provider}`, { defaultValue: p.provider })}
              </span>
              <span className="font-mono text-xs text-muted-foreground">
                {p.host ? `${p.host}:${String(p.port)}` : '-'}
              </span>
              {p.credentialName ? (
                <Badge
                  variant={
                    p.credentialStatus === 'missing' ? 'warning' : 'muted'
                  }
                >
                  {p.credentialStatus === 'missing'
                    ? t('profiles.credentialMissing', {
                        name: p.credentialName,
                      })
                    : p.credentialName}
                </Badge>
              ) : null}
              <span className="text-xs text-muted-foreground">
                {t('profiles.heldBy')}
              </span>
              <HeldBy p={p} />
              {isRoot && p.heldBy !== 'this' ? (
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setClaiming(p)
                  }}
                >
                  {t('handoff.claim')}
                </Button>
              ) : null}
              {canWrite ? (
                <ConfirmAction
                  trigger={(open) => (
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={del.isPending}
                      onClick={open}
                    >
                      {t('profiles.remove')}
                    </Button>
                  )}
                  title={t('profiles.removeTitle', { name: p.name })}
                  consequences={[t('profiles.removeConsequence')]}
                  confirmLabel={t('profiles.remove')}
                  pending={del.isPending}
                  onConfirm={(close) => {
                    del.mutate(p.id, {
                      onSuccess: () => {
                        toast.add({
                          title: t('profiles.removed', { name: p.name }),
                          type: 'success',
                        })
                        close()
                      },
                    })
                  }}
                />
              ) : null}
            </li>
          ))}
        </ul>
      )}
      {showTrusted && canWrite ? <TrustedList /> : null}
      {claiming ? (
        <NodeHandoffDialog
          target={{
            mode: 'claim',
            profileId: claiming.id,
            profileName: claiming.name,
          }}
          onClose={() => {
            setClaiming(null)
          }}
        />
      ) : null}
      <ImportDialog open={importing} onOpenChange={setImporting} />
      <SealedDialog open={sealing} onOpenChange={setSealing} />
    </section>
  )
}

// ref: 4ad227565fc7
