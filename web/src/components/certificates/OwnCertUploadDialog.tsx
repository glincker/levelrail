import { useId, useState, type FormEvent } from 'react'
import {
  CertificateGlassIcon,
  KeyGlassIcon,
  LinkGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import {
  LOST_HOSTS_CODE,
  lostHostsOf,
  SwapError,
  useSaveOwnCert,
  useValidateOwnCert,
  type OwnCert,
  type OwnCertValidation,
} from '../../queries/tlsLibrary'
import { DropZone, FileTile, PasteField, PasteToggle } from './CertDropZone'
import { hasSelfSignedRoot, sortCertFiles } from './certFiles'
import { OwnCertReport } from './OwnCertReport'
import {
  LostHostsConfirm,
  SkipCheckToggle,
  SwapFailure,
  SwapHostList,
  SwapPreview,
} from './SwapReview'

type Slot = 'cert' | 'key' | 'chain'
const SLOTS: readonly Slot[] = ['cert', 'key', 'chain']
const SLOT_ICON = {
  cert: CertificateGlassIcon,
  key: KeyGlassIcon,
  chain: LinkGlassIcon,
} as const

// Server messages name the part they are about; anything unclear stays on the certificate.
function slotOfMessage(msg: string): Slot {
  const m = msg.toLowerCase()
  if (m.includes('private key') || /\bkey\b/.test(m)) return 'key'
  if (m.includes('chain') || m.includes('intermediate')) return 'chain'
  return 'cert'
}

function UploadForm({
  target,
  onDone,
}: {
  target: OwnCert | null
  onDone: () => void
}) {
  const formId = useId()
  const { t } = useTranslation('ownCerts')
  const validate = useValidateOwnCert()
  const save = useSaveOwnCert()
  const [name, setName] = useState(target?.name ?? '')
  const [cert, setCert] = useState('')
  const [key, setKey] = useState('')
  const [chain, setChain] = useState('')
  const [result, setResult] = useState<OwnCertValidation | null>(null)
  const [confirmLost, setConfirmLost] = useState(false)
  const [skipCheck, setSkipCheck] = useState(false)
  const [saved, setSaved] = useState<OwnCert | null>(null)
  const [fileNames, setFileNames] = useState<Partial<Record<Slot, string>>>({})
  const [fileError, setFileError] = useState('')
  const { t: tCommon } = useTranslation('common')
  const pending = validate.isPending || save.isPending
  const ready = cert.trim() !== '' && key.trim() !== ''
  const checked = result?.valid === true
  const lost = target ? lostHostsOf(result) : []
  const blocked = checked && lost.length > 0 && !confirmLost

  // Any edit invalidates the check, so what gets saved is what was shown.
  const edit = (set: (v: string) => void) => (v: string) => {
    set(v)
    setResult(null)
    setConfirmLost(false)
    validate.reset()
    save.reset()
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready || pending || blocked) return
    const vars = { id: target?.id, name: name.trim(), cert, key, chain }
    if (!checked) {
      validate.mutate(vars, {
        onSuccess: (res) => {
          setResult(res)
          validate.reset()
        },
      })
      return
    }
    const swap = target ? { confirmLostHosts: confirmLost, skipCheck } : {}
    save.mutate(
      { ...vars, ...swap },
      {
        onSuccess: (next) => {
          setKey('')
          save.reset()
          toast.add({
            title: t('upload.saved', { name: next.name }),
            type: 'success',
          })
          // Keep the dialog open when there is something to read about the swap.
          if (next.swap_check?.length || next.swap_warning) setSaved(next)
          else onDone()
        },
        onError: (err) => {
          // The hosts changed since the preview: show the new list to confirm.
          if (
            err instanceof SwapError &&
            err.body?.code === LOST_HOSTS_CODE &&
            err.body.report &&
            err.body.impact
          ) {
            setResult({
              valid: true,
              report: err.body.report,
              impact: err.body.impact,
            })
            setConfirmLost(false)
          }
        },
      },
    )
  }

  const error = validate.error ?? save.error
  const values: Record<Slot, string> = { cert, key, chain }
  const setters: Record<Slot, (v: string) => void> = {
    cert: edit(setCert),
    key: edit(setKey),
    chain: edit(setChain),
  }
  const slotLabel: Record<Slot, string> = {
    cert: t('upload.cert'),
    key: t('upload.key'),
    chain: t('upload.chain'),
  }
  const slotErrors: Record<Slot, string[]> = { cert: [], key: [], chain: [] }
  for (const m of [
    ...(error ? [error.message] : []),
    ...(result?.report.errors ?? []),
  ]) {
    slotErrors[slotOfMessage(m)].push(m)
  }
  const takeFiles = async (files: File[]) => {
    const bad = (result?.report.errors ?? []).some(
      (m) => slotOfMessage(m) === 'cert',
    )
    const sorted = await sortCertFiles(files, {
      cert: bad || slotErrors.cert.length > 0 ? undefined : cert,
    })
    setFileError(
      sorted.failed
        .map((f) => tCommon(`fileRead.${f.reason}`, { name: f.name }))
        .join(' '),
    )
    for (const slot of SLOTS) {
      const next = sorted.values[slot]
      if (next !== undefined && next !== values[slot]) setters[slot](next)
    }
    setFileNames((prev) => ({ ...prev, ...sorted.names }))
  }

  if (saved) {
    return (
      <div className="space-y-3">
        {saved.swap_warning ? (
          <p role="status" className="text-sm text-tone-warning">
            {saved.swap_warning}
          </p>
        ) : null}
        {saved.no_longer_covered?.length ? (
          <p className="text-sm">
            <span className="font-semibold">{t('swap.lost')}</span>{' '}
            {saved.no_longer_covered.join(', ')}
          </p>
        ) : null}
        <SwapHostList hosts={saved.swap_check ?? []} />
        <ModalFooter>
          <Button type="button" onClick={onDone}>
            {t('swap.done')}
          </Button>
        </ModalFooter>
      </div>
    )
  }

  return (
    <form id={formId} onSubmit={submit} className="space-y-3">
      {target ? null : (
        <div className="space-y-1">
          <Label htmlFor="own-cert-name">{t('upload.name')}</Label>
          <Input
            id="own-cert-name"
            value={name}
            maxLength={120}
            placeholder={t('upload.namePlaceholder')}
            onChange={(e) => {
              edit(setName)(e.target.value)
            }}
          />
        </div>
      )}
      <DropZone
        title={t('upload.drop')}
        hint={t('upload.dropHint')}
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
      <ul className="grid items-start gap-2 sm:grid-cols-3">
        {SLOTS.map((slot) => (
          <FileTile
            key={slot}
            icon={SLOT_ICON[slot]}
            optional={slot === 'chain'}
            label={slotLabel[slot]}
            fileName={fileNames[slot]}
            filled={values[slot].trim() !== ''}
            errors={slotErrors[slot]}
            onRemove={() => {
              setters[slot]('')
              setFileNames((prev) => ({ ...prev, [slot]: undefined }))
            }}
          />
        ))}
      </ul>
      <PasteToggle>
        <PasteField
          id="own-cert-pem"
          label={slotLabel.cert}
          value={cert}
          onChange={setters.cert}
        />
        <PasteField
          id="own-cert-key"
          label={slotLabel.key}
          value={key}
          onChange={setters.key}
        />
        <PasteField
          id="own-cert-chain"
          label={slotLabel.chain}
          value={chain}
          onChange={setters.chain}
        />
      </PasteToggle>
      <SwapFailure error={save.error} />
      {result ? (
        <OwnCertReport
          result={result}
          hideErrors
          hasRoot={hasSelfSignedRoot(`${cert}\n${chain}`)}
        />
      ) : null}
      {target && checked && result ? (
        <>
          <SwapPreview preview={result} />
          <LostHostsConfirm
            hosts={lost}
            checked={confirmLost}
            onChange={setConfirmLost}
          />
          <SkipCheckToggle checked={skipCheck} onChange={setSkipCheck} />
        </>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('upload.cancel')}
        </Button>
        <Button
          type="submit"
          form={formId}
          writeAction
          disabled={!ready || pending || blocked}
        >
          {checked ? t('upload.save') : t('upload.check')}
        </Button>
      </ModalFooter>
    </form>
  )
}

/** Upload a new certificate, or replace `target` with a new version. */
export function OwnCertUploadDialog({
  open,
  target,
  onOpenChange,
}: {
  open: boolean
  target: OwnCert | null
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('ownCerts')
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="md"
      title={
        target
          ? t('upload.replaceTitle', { name: target.name })
          : t('upload.title')
      }
      subtitle={t('upload.description')}
      focusBody
    >
      <div className="grid gap-4">
        <UploadForm
          target={target}
          onDone={() => {
            onOpenChange(false)
          }}
        />
      </div>
    </ModalShell>
  )
}

// ref: cae34de57f61
