import { useState, type ChangeEvent, type FormEvent } from 'react'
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
import { CertMessages } from './CertMessages'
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
      <PemField
        id="own-cert-pem"
        label={t('upload.cert')}
        fileLabel={t('upload.certFile')}
        value={cert}
        onChange={edit(setCert)}
      />
      <PemField
        id="own-cert-key"
        label={t('upload.key')}
        fileLabel={t('upload.keyFile')}
        value={key}
        onChange={edit(setKey)}
      />
      <PemField
        id="own-cert-chain"
        label={t('upload.chain')}
        fileLabel={t('upload.chainFile')}
        value={chain}
        onChange={edit(setChain)}
      />
      {error ? (
        <CertMessages
          tone="danger"
          title={t('report.problems')}
          messages={[error.message]}
        />
      ) : null}
      <SwapFailure error={save.error} />
      {result ? <OwnCertReport result={result} /> : null}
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
