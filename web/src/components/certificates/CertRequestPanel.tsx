import { useId, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CertificateGlassIcon, LinkGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { downloadText } from '../../lib/sqlConsole/export'
import {
  certRequestsQueryOptions,
  KEY_ALGORITHMS,
  useCancelCertRequest,
  useCompleteCertRequest,
  useCreateCertRequest,
  useRemoveCertRequest,
  type CertRequest,
  type KeyAlgorithm,
} from '../../queries/tlsLibraryRequests'
import { CodeBlock } from '../ui/code-block'
import { LoadError } from '../LoadError'
import { CertMessages } from './CertMessages'
import { DropZone, FileTile, PasteField, PasteToggle } from './CertDropZone'
import { sortCertFiles, type CertValues } from './certFiles'

const downloadCsr = (r: CertRequest) => {
  const file = r.name.replace(/[^a-z0-9.-]+/gi, '_')
  downloadText(`${file}.csr`, 'application/pkcs10', r.csr_pem)
}

function CsrView({ request }: { request: CertRequest }) {
  const { t } = useTranslation('ownCerts')
  return (
    <div className="space-y-2">
      <p className="text-sm">{t('request.created')}</p>
      <CodeBlock code={request.csr_pem} label={t('request.csr')} />
      <div className="flex justify-end gap-2">
        <Button
          type="button"
          size="sm"
          onClick={() => {
            downloadCsr(request)
          }}
        >
          {t('request.download')}
        </Button>
      </div>
    </div>
  )
}

function NewRequestForm({ onDone }: { onDone: () => void }) {
  const formId = useId()
  const { t } = useTranslation('ownCerts')
  const create = useCreateCertRequest()
  const [name, setName] = useState('')
  const [sans, setSans] = useState('')
  const [key, setKey] = useState<KeyAlgorithm>('ecdsa-p256')
  const [org, setOrg] = useState('')
  const [unit, setUnit] = useState('')
  const names = sans.split(/[\s,]+/).filter(Boolean)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (names.length === 0 || create.isPending) return
    create.mutate({
      name: name.trim(),
      sans: names,
      key_algorithm: key,
      organization: org.trim(),
      org_unit: unit.trim(),
    })
  }

  if (create.data) return <CsrView request={create.data} />
  return (
    <form id={formId} onSubmit={submit} className="space-y-3">
      <div className="space-y-1">
        <Label htmlFor="csr-sans">{t('request.sans')}</Label>
        <Textarea
          id="csr-sans"
          rows={2}
          value={sans}
          spellCheck={false}
          placeholder="app.example.com *.example.com"
          className="font-mono text-xs"
          onChange={(e) => {
            setSans(e.target.value)
          }}
        />
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1">
          <Label htmlFor="csr-name">{t('upload.name')}</Label>
          <Input
            id="csr-name"
            value={name}
            maxLength={120}
            placeholder={t('upload.namePlaceholder')}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor="csr-key">{t('request.keyType')}</Label>
          <NativeSelect
            id="csr-key"
            value={key}
            onChange={(e) => {
              setKey(e.target.value as KeyAlgorithm)
            }}
          >
            {KEY_ALGORITHMS.map((a) => (
              <option key={a} value={a}>
                {t(`request.key.${a}`)}
              </option>
            ))}
          </NativeSelect>
        </div>
        <div className="space-y-1">
          <Label htmlFor="csr-org">{t('request.org')}</Label>
          <Input
            id="csr-org"
            value={org}
            maxLength={64}
            onChange={(e) => {
              setOrg(e.target.value)
            }}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="csr-unit">{t('request.unit')}</Label>
          <Input
            id="csr-unit"
            value={unit}
            maxLength={64}
            onChange={(e) => {
              setUnit(e.target.value)
            }}
          />
        </div>
      </div>
      {create.error ? (
        <CertMessages
          tone="danger"
          title={t('report.problems')}
          messages={[create.error.message]}
        />
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('upload.cancel')}
        </Button>
        <Button
          type="submit"
          form={formId}
          writeAction
          disabled={names.length === 0 || create.isPending}
        >
          {t('request.create')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function CompleteForm({
  request,
  onDone,
}: {
  request: CertRequest
  onDone: () => void
}) {
  const formId = useId()
  const { t } = useTranslation('ownCerts')
  const complete = useCompleteCertRequest(request.id)
  const [cert, setCert] = useState('')
  const [chain, setChain] = useState('')
  const [fileNames, setFileNames] = useState<CertValues>({})
  const [fileError, setFileError] = useState('')
  const { t: tCommon } = useTranslation('common')

  const takeFiles = async (files: File[]) => {
    const { values, names, failed } = await sortCertFiles(files, {
      cert: complete.error ? undefined : cert,
    })
    setFileError(
      failed
        .map((f) => tCommon(`fileRead.${f.reason}`, { name: f.name }))
        .join(' '),
    )
    if (values.cert !== undefined) setCert(values.cert)
    if (values.chain !== undefined) setChain(values.chain)
    setFileNames((prev) => ({ ...prev, ...names }))
    complete.reset()
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!cert.trim() || complete.isPending) return
    complete.mutate(
      { cert, chain },
      {
        onSuccess: () => {
          toast.add({
            title: t('upload.saved', { name: request.name }),
            type: 'success',
          })
          onDone()
        },
      },
    )
  }

  return (
    <form id={formId} onSubmit={submit} className="space-y-3">
      <DropZone
        title={t('upload.drop')}
        hint={t('request.dropHint')}
        browseLabel={t('upload.browse')}
        onFiles={(files) => {
          void takeFiles(files)
        }}
      />
      {fileError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {fileError}
        </p>
      ) : null}
      <ul className="grid items-start gap-2 sm:grid-cols-2">
        <FileTile
          icon={CertificateGlassIcon}
          label={t('upload.cert')}
          fileName={fileNames.cert}
          filled={cert.trim() !== ''}
          errors={[]}
          onRemove={() => {
            setCert('')
            setFileNames((prev) => ({ ...prev, cert: undefined }))
          }}
        />
        <FileTile
          icon={LinkGlassIcon}
          optional
          label={t('upload.chain')}
          fileName={fileNames.chain}
          filled={chain.trim() !== ''}
          errors={[]}
          onRemove={() => {
            setChain('')
            setFileNames((prev) => ({ ...prev, chain: undefined }))
          }}
        />
      </ul>
      <PasteToggle>
        <PasteField
          id="csr-signed"
          label={t('upload.cert')}
          value={cert}
          onChange={setCert}
        />
        <PasteField
          id="csr-chain"
          label={t('upload.chain')}
          value={chain}
          onChange={setChain}
        />
      </PasteToggle>
      {complete.error ? (
        <CertMessages
          tone="danger"
          title={t('report.problems')}
          messages={[complete.error.message]}
        />
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('upload.cancel')}
        </Button>
        <Button
          type="submit"
          form={formId}
          writeAction
          disabled={!cert.trim() || complete.isPending}
        >
          {t('request.complete')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function RequestLabel({ request }: { request: CertRequest }) {
  return (
    <>
      <span className="font-medium">{request.name}</span>{' '}
      <span className="text-xs text-muted-foreground">
        {(request.sans ?? []).join(', ')}
      </span>
    </>
  )
}

function PastRequests({
  items,
  onRemove,
}: {
  items: CertRequest[]
  onRemove: (r: CertRequest) => void
}) {
  const { t } = useTranslation('ownCerts')
  const [shown, setShown] = useState(false)
  return (
    <div className="space-y-1">
      <Button
        type="button"
        size="sm"
        variant="ghost"
        aria-expanded={shown}
        aria-controls="cert-requests-past"
        onClick={() => {
          setShown(!shown)
        }}
      >
        {shown
          ? t('request.hidePast')
          : t('request.showPast', { count: items.length })}
      </Button>
      <ul
        id="cert-requests-past"
        hidden={!shown}
        className="max-h-48 divide-y divide-border overflow-y-auto"
      >
        {items.map((r) => (
          <li
            key={r.id}
            className="flex flex-wrap items-center justify-between gap-2 py-1.5 text-sm"
          >
            <span className="min-w-0 flex-1 break-all">
              <RequestLabel request={r} />{' '}
              <Badge variant="muted">{t(`request.status.${r.status}`)}</Badge>
              {r.status === 'expired' ? (
                <span className="block text-xs text-muted-foreground">
                  {t('request.expiredHint')}
                </span>
              ) : null}
            </span>
            <Button
              size="sm"
              variant="outline"
              writeAction
              aria-label={t('request.removeLabel', { name: r.name })}
              onClick={() => {
                onRemove(r)
              }}
            >
              {t('request.remove')}
            </Button>
          </li>
        ))}
      </ul>
    </div>
  )
}

type Open =
  | { kind: 'new' }
  | { kind: 'complete' | 'cancel' | 'remove'; request: CertRequest }
  | null

/** Ask a company CA for a certificate: the private key never leaves the server. */
export function CertRequestPanel() {
  const { t } = useTranslation('ownCerts')
  const list = useQuery(certRequestsQueryOptions())
  const cancel = useCancelCertRequest()
  const remove = useRemoveCertRequest()
  const [open, setOpen] = useState<Open>(null)
  const items = list.data?.items ?? []
  const pending = items.filter((r) => r.status === 'pending')
  const past = items.filter(
    (r) => r.status === 'cancelled' || r.status === 'expired',
  )
  const close = () => {
    setOpen(null)
    cancel.reset()
    remove.reset()
  }

  return (
    <section
      aria-labelledby="cert-requests-title"
      className="min-w-0 space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="cert-requests-title" className="text-sm font-semibold">
          {t('request.title')}
        </h2>
        <Button
          size="sm"
          variant="outline"
          writeAction
          onClick={() => {
            setOpen({ kind: 'new' })
          }}
        >
          {t('request.open')}
        </Button>
      </div>
      {list.isError ? (
        <LoadError
          error={list.error}
          onRetry={() => {
            void list.refetch()
          }}
        />
      ) : pending.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('request.empty')}</p>
      ) : (
        <ul className="max-h-48 divide-y divide-border overflow-y-auto">
          {pending.map((r) => (
            <li
              key={r.id}
              className="flex flex-wrap items-center justify-between gap-2 py-1.5 text-sm"
            >
              <span className="min-w-0 break-all">
                <RequestLabel request={r} />
              </span>
              <span className="flex flex-wrap gap-1">
                <Button
                  size="sm"
                  variant="outline"
                  aria-label={t('request.downloadLabel', { name: r.name })}
                  onClick={() => {
                    downloadCsr(r)
                  }}
                >
                  {t('request.download')}
                </Button>
                <Button
                  size="sm"
                  writeAction
                  aria-label={t('request.completeLabel', { name: r.name })}
                  onClick={() => {
                    setOpen({ kind: 'complete', request: r })
                  }}
                >
                  {t('request.complete')}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  writeAction
                  aria-label={t('request.cancelLabel', { name: r.name })}
                  onClick={() => {
                    setOpen({ kind: 'cancel', request: r })
                  }}
                >
                  {t('request.cancel')}
                </Button>
              </span>
            </li>
          ))}
        </ul>
      )}
      {!list.isError && past.length > 0 ? (
        <PastRequests
          items={past}
          onRemove={(request) => {
            setOpen({ kind: 'remove', request })
          }}
        />
      ) : null}
      <ModalShell
        open={open?.kind === 'new' || open?.kind === 'complete'}
        onOpenChange={(next) => {
          if (!next) close()
        }}
        size="md"
        title={
          open?.kind === 'complete'
            ? t('request.completeLabel', { name: open.request.name })
            : t('request.open')
        }
        subtitle={t('request.description')}
        focusBody
      >
        <div className="grid gap-4">
          {open?.kind === 'new' ? <NewRequestForm onDone={close} /> : null}
          {open?.kind === 'complete' ? (
            <CompleteForm request={open.request} onDone={close} />
          ) : null}
        </div>
      </ModalShell>
      <ConfirmDialog
        open={open?.kind === 'cancel'}
        onOpenChange={(next) => {
          if (!next) close()
        }}
        tone="destructive"
        title={t('request.cancelLabel', {
          name: open?.kind === 'cancel' ? open.request.name : '',
        })}
        description={t('request.cancelDescription')}
        confirmLabel={t('request.cancel')}
        pending={cancel.isPending}
        error={cancel.error?.message}
        onConfirm={() => {
          if (open?.kind !== 'cancel') return
          cancel.mutate(open.request.id, { onSuccess: close })
        }}
      />
      <ConfirmDialog
        open={open?.kind === 'remove'}
        onOpenChange={(next) => {
          if (!next) close()
        }}
        tone="destructive"
        title={t('request.removeLabel', {
          name: open?.kind === 'remove' ? open.request.name : '',
        })}
        description={t('request.removeDescription')}
        confirmLabel={t('request.remove')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (open?.kind !== 'remove') return
          remove.mutate(open.request.id, { onSuccess: close })
        }}
      />
    </section>
  )
}

// ref: 309c75b3eea4
