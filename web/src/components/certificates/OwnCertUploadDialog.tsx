import {
  useId,
  useState,
  type ChangeEvent,
  type DragEvent,
  type FormEvent,
} from 'react'
import {
  CertificateGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  FileTextGlassIcon,
  KeyGlassIcon,
  LinkGlassIcon,
  UploadGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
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
import { OwnCertReport } from './OwnCertReport'
import {
  LostHostsConfirm,
  SkipCheckToggle,
  SwapFailure,
  SwapHostList,
  SwapPreview,
} from './SwapReview'

export function PemField({
  id,
  label,
  fileLabel,
  value,
  onChange,
}: {
  id: string
  label: string
  fileLabel: string
  value: string
  onChange: (next: string) => void
}) {
  const readFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (file) onChange(await file.text())
  }
  return (
    <div className="grid gap-1 sm:grid-cols-[1fr_12rem] sm:items-end sm:gap-2">
      <div className="space-y-1">
        <Label htmlFor={id}>{label}</Label>
        <Textarea
          id={id}
          value={value}
          rows={3}
          spellCheck={false}
          autoComplete="off"
          className="max-h-32 font-mono text-xs"
          placeholder="-----BEGIN"
          onChange={(e) => {
            onChange(e.target.value)
          }}
        />
      </div>
      <Input
        type="file"
        aria-label={fileLabel}
        accept=".pem,.crt,.cer,.key"
        onChange={(e) => {
          void readFile(e)
        }}
      />
    </div>
  )
}

type Slot = 'cert' | 'key' | 'chain'
const SLOTS: readonly Slot[] = ['cert', 'key', 'chain']
const SLOT_ICON = {
  cert: CertificateGlassIcon,
  key: KeyGlassIcon,
  chain: LinkGlassIcon,
} as const

// Sorts a dropped file by its PEM header. Anything else (DER, PFX) goes to the
// certificate slot so the server check returns its convert message.
function slotOf(text: string, taken: Partial<Record<Slot, string>>): Slot {
  if (/-----BEGIN [A-Z ]*PRIVATE KEY-----/.test(text)) return 'key'
  if (text.includes('-----BEGIN CERTIFICATE-----') && taken.cert) return 'chain'
  return 'cert'
}

// Server messages name the part they are about; anything unclear stays on the certificate.
function slotOfMessage(msg: string): Slot {
  const m = msg.toLowerCase()
  if (m.includes('private key') || /\bkey\b/.test(m)) return 'key'
  if (m.includes('chain') || m.includes('intermediate')) return 'chain'
  return 'cert'
}

function SlotTile({
  slot,
  label,
  fileName,
  filled,
  errors,
  onRemove,
}: {
  slot: Slot
  label: string
  fileName?: string
  filled: boolean
  errors: readonly string[]
  onRemove: () => void
}) {
  const { t } = useTranslation('ownCerts')
  const Icon = SLOT_ICON[slot]
  const optional = slot === 'chain'
  return (
    <li
      className={cn(
        'flex min-w-0 flex-wrap items-center gap-2 rounded-md border px-2.5 py-2',
        errors.length > 0
          ? 'border-tone-danger-border bg-tone-danger-soft'
          : filled
            ? 'border-tone-success-border bg-tone-success-soft'
            : 'border-border bg-card',
      )}
    >
      <Icon
        size="1.2em"
        aria-hidden="true"
        className={filled ? 'text-tone-success' : 'text-muted-foreground'}
      />
      <span className="flex min-w-0 flex-1 flex-col leading-tight">
        <span className="truncate text-xs font-medium text-foreground">
          {label}
        </span>
        <span
          className={cn(
            'flex items-center gap-1 truncate text-[0.6875rem]',
            filled
              ? 'text-tone-success'
              : optional
                ? 'text-muted-foreground'
                : 'text-tone-warning',
          )}
        >
          {filled ? (
            <CircleCheckGlassIcon size="1em" aria-hidden="true" />
          ) : optional ? null : (
            <CircleAlertGlassIcon size="1em" aria-hidden="true" />
          )}
          <span className="truncate" title={fileName}>
            {filled
              ? (fileName ?? t('upload.tile.pasted'))
              : optional
                ? t('upload.tile.optional')
                : t('upload.tile.missing')}
          </span>
        </span>
      </span>
      {filled ? (
        <Button
          type="button"
          variant="ghost"
          size="icon-xs"
          aria-label={t('upload.tile.remove', { what: label })}
          onClick={onRemove}
        >
          <XGlassIcon size="1em" aria-hidden="true" />
        </Button>
      ) : null}
      {errors.length > 0 ? (
        <ul role="alert" className="basis-full space-y-0.5">
          {errors.map((m) => (
            <li key={m} className="text-[0.6875rem] text-tone-danger">
              {m}
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  )
}

function DropZone({ onFiles }: { onFiles: (files: File[]) => void }) {
  const { t } = useTranslation('ownCerts')
  const inputId = useId()
  const [over, setOver] = useState(false)
  const drop = (e: DragEvent<HTMLLabelElement>) => {
    e.preventDefault()
    setOver(false)
    onFiles(Array.from(e.dataTransfer.files))
  }
  return (
    <label
      htmlFor={inputId}
      onDragOver={(e) => {
        e.preventDefault()
        setOver(true)
      }}
      onDragLeave={() => {
        setOver(false)
      }}
      onDrop={drop}
      className={cn(
        'flex cursor-pointer flex-col items-center gap-1.5 rounded-lg border-2 border-dashed px-4 py-6 text-center transition-colors focus-within:ring-2 focus-within:ring-ring motion-reduce:transition-none',
        over
          ? 'border-primary bg-primary/5'
          : 'border-border hover:border-muted-foreground/50 hover:bg-muted/40',
      )}
    >
      <span className="inline-flex size-10 items-center justify-center rounded-full bg-muted text-muted-foreground">
        <UploadGlassIcon size="1.3em" aria-hidden="true" />
      </span>
      <span className="text-sm font-medium text-foreground">
        {t('upload.drop')}
      </span>
      <span className="text-xs text-muted-foreground">
        {t('upload.dropHint')}
      </span>
      <input
        id={inputId}
        type="file"
        multiple
        accept=".pem,.crt,.cer,.key,.der,.pfx,.p12"
        aria-label={t('upload.browse')}
        className="sr-only"
        onChange={(e: ChangeEvent<HTMLInputElement>) => {
          onFiles(Array.from(e.target.files ?? []))
          e.target.value = ''
        }}
      />
    </label>
  )
}

function PasteField({
  id,
  label,
  value,
  onChange,
}: {
  id: string
  label: string
  value: string
  onChange: (next: string) => void
}) {
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>{label}</Label>
      <Textarea
        id={id}
        value={value}
        rows={3}
        spellCheck={false}
        autoComplete="off"
        className="max-h-32 font-mono text-xs"
        placeholder="-----BEGIN"
        onChange={(e) => {
          onChange(e.target.value)
        }}
      />
    </div>
  )
}

function UploadForm({
  target,
  onDone,
}: {
  target: OwnCert | null
  onDone: () => void
}) {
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
  const [paste, setPaste] = useState(false)
  const [fileNames, setFileNames] = useState<Partial<Record<Slot, string>>>({})
  const pasteId = useId()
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
    const taken: Partial<Record<Slot, string>> = { cert: cert || undefined }
    const names: Partial<Record<Slot, string>> = {}
    for (const file of files) {
      const text = await file.text()
      const slot = slotOf(text, taken)
      // Extra intermediates append to the chain instead of replacing it.
      taken[slot] =
        slot === 'chain' && taken.chain ? `${taken.chain}\n${text}` : text
      names[slot] = names[slot] ? `${names[slot]}, ${file.name}` : file.name
    }
    for (const slot of SLOTS) {
      const next = taken[slot]
      if (next !== undefined && next !== values[slot]) setters[slot](next)
    }
    setFileNames((prev) => ({ ...prev, ...names }))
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
        <DialogFooter>
          <Button type="button" onClick={onDone}>
            {t('swap.done')}
          </Button>
        </DialogFooter>
      </div>
    )
  }

  return (
    <form onSubmit={submit} className="space-y-3">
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
        onFiles={(files) => {
          void takeFiles(files)
        }}
      />
      <ul className="grid items-start gap-2 sm:grid-cols-3">
        {SLOTS.map((slot) => (
          <SlotTile
            key={slot}
            slot={slot}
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
      <Button
        type="button"
        variant="ghost"
        size="sm"
        aria-expanded={paste}
        aria-controls={pasteId}
        onClick={() => {
          setPaste((v) => !v)
        }}
      >
        <FileTextGlassIcon size="1.1em" aria-hidden="true" />
        {paste ? t('upload.pasteHide') : t('upload.pasteShow')}
      </Button>
      <div id={pasteId} hidden={!paste} className="space-y-3">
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
      </div>
      <SwapFailure error={save.error} />
      {result ? <OwnCertReport result={result} hideErrors /> : null}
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
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('upload.cancel')}
        </Button>
        <Button
          type="submit"
          writeAction
          disabled={!ready || pending || blocked}
        >
          {checked ? t('upload.save') : t('upload.check')}
        </Button>
      </DialogFooter>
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
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>
            {target
              ? t('upload.replaceTitle', { name: target.name })
              : t('upload.title')}
          </DialogTitle>
          <DialogDescription>{t('upload.description')}</DialogDescription>
        </DialogHeader>
        <UploadForm
          target={target}
          onDone={() => {
            onOpenChange(false)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}

// ref: cae34de57f61
