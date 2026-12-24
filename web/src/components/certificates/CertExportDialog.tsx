import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { CertificateGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { BrandIcon } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import {
  exportCertificate,
  type CertExportFormat,
  type CertExportSource,
} from '../../queries/certExport'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  source: CertExportSource
  // Shown in the description and typed to confirm a key export.
  label: string
}

const FORMATS: CertExportFormat[] = ['pem-bundle', 'pfx', 'jks', 'k8s-secret']
const MIN_PASSWORD = 8

function needsPassword(f: CertExportFormat): boolean {
  return f === 'pfx' || f === 'jks'
}

function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

function FormatTile({
  format,
  active,
  onPick,
}: {
  format: CertExportFormat
  active: boolean
  onPick: () => void
}) {
  const { t } = useTranslation('certExport')
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onPick}
      className={cn(
        'flex min-w-[10rem] flex-1 items-start gap-2 rounded-lg border p-3 text-left transition-colors',
        active
          ? 'border-(--glinr-accent-solid) bg-muted'
          : 'border-border hover:bg-muted/60',
      )}
    >
      {format === 'k8s-secret' ? (
        <BrandIcon name="kubernetes" className="mt-0.5 size-5 shrink-0" />
      ) : format === 'jks' ? (
        <BrandIcon name="java" className="mt-0.5 size-5 shrink-0" />
      ) : (
        <CertificateGlassIcon className="mt-0.5 size-5 shrink-0" />
      )}
      <span className="min-w-0">
        <span className="block text-sm font-medium">
          {t(`format.${format}.name`)}
        </span>
        <span className="block text-xs text-muted-foreground">
          {t(`format.${format}.hint`)}
        </span>
      </span>
    </button>
  )
}

// A DNS-1123 label is what Kubernetes accepts for a Secret name.
function defaultSecretName(label: string, id?: string): string {
  const slug = label
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63 - '-tls'.length)
    .replace(/-+$/, '')
  return slug ? `${slug}-tls` : (id ?? '')
}

function ExportForm({
  source,
  label,
  onDone,
}: Omit<Props, 'open' | 'onOpenChange'> & { onDone: () => void }) {
  const { t } = useTranslation('certExport')
  const [format, setFormat] = useState<CertExportFormat>('pem-bundle')
  const [includeKey, setIncludeKey] = useState(false)
  const [typed, setTyped] = useState('')
  const [name, setName] = useState(() => defaultSecretName(label, source.id))
  const [namespace, setNamespace] = useState('')
  const [password, setPassword] = useState('')
  const [again, setAgain] = useState('')
  const [legacy, setLegacy] = useState(false)
  const withPassword = needsPassword(format)
  const keyOn = includeKey || withPassword
  const run = useMutation({
    mutationFn: exportCertificate,
    // The request holds the password, so it must not linger in the mutation cache.
    gcTime: 0,
    onSuccess: (file) => {
      saveBlob(file.blob, file.filename)
      toast.add({
        title: t('done', { file: file.filename }),
        type: 'success',
      })
      onDone()
    },
  })
  const passwordOk =
    !withPassword || (password.length >= MIN_PASSWORD && password === again)
  const confirmed = (!keyOn || typed.trim() === label) && passwordOk
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!confirmed || run.isPending) return
    run.mutate({
      source,
      format,
      includeKey: keyOn,
      password: withPassword ? password : undefined,
      legacy: withPassword && legacy ? true : undefined,
      name: name.trim() || undefined,
      namespace: namespace.trim() || undefined,
    })
  }

  return (
    <form onSubmit={submit} className="space-y-4">
      <div
        role="group"
        aria-label={t('formatLabel')}
        className="flex flex-wrap gap-2"
      >
        {FORMATS.map((f) => (
          <FormatTile
            key={f}
            format={f}
            active={format === f}
            onPick={() => {
              setFormat(f)
            }}
          />
        ))}
      </div>
      {format === 'k8s-secret' ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1">
            <Label htmlFor="cert-export-name">{t('k8s.name')}</Label>
            <Input
              id="cert-export-name"
              value={name}
              maxLength={253}
              placeholder={t('k8s.namePlaceholder')}
              onChange={(e) => {
                setName(e.target.value)
              }}
            />
          </div>
          <div className="space-y-1">
            <Label htmlFor="cert-export-ns">{t('k8s.namespace')}</Label>
            <Input
              id="cert-export-ns"
              value={namespace}
              maxLength={63}
              placeholder="default"
              onChange={(e) => {
                setNamespace(e.target.value)
              }}
            />
          </div>
        </div>
      ) : null}
      {withPassword ? (
        <div className="space-y-3">
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="cert-export-pw">{t('password.label')}</Label>
              <Input
                id="cert-export-pw"
                type="password"
                autoComplete="new-password"
                value={password}
                onChange={(e) => {
                  setPassword(e.target.value)
                }}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="cert-export-pw2">{t('password.again')}</Label>
              <Input
                id="cert-export-pw2"
                type="password"
                autoComplete="new-password"
                value={again}
                onChange={(e) => {
                  setAgain(e.target.value)
                }}
              />
            </div>
          </div>
          <p className="text-xs text-muted-foreground">
            {password !== '' && password.length < MIN_PASSWORD
              ? t('password.short', { count: MIN_PASSWORD })
              : password !== '' && again !== '' && password !== again
                ? t('password.mismatch')
                : t(`password.hint.${format}`)}
          </p>
          <div className="flex items-center justify-between gap-3">
            <Label htmlFor="cert-export-legacy" className="text-xs">
              {t('legacy')}
            </Label>
            <Switch
              id="cert-export-legacy"
              size="sm"
              checked={legacy}
              onCheckedChange={setLegacy}
            />
          </div>
        </div>
      ) : null}
      <div className="flex items-center justify-between gap-3 rounded-lg border border-border p-3">
        <Label htmlFor="cert-export-key" className="text-sm">
          {t('key.toggle')}
        </Label>
        <Switch
          id="cert-export-key"
          checked={keyOn}
          disabled={withPassword}
          onCheckedChange={(v) => {
            setIncludeKey(v)
            setTyped('')
          }}
        />
      </div>
      {keyOn ? (
        <div
          role="alert"
          className="space-y-2 rounded-lg border border-tone-danger-border bg-tone-danger-soft p-3 text-xs text-tone-danger"
        >
          <p className="flex items-start gap-2">
            <TriangleAlertGlassIcon className="mt-0.5 size-4 shrink-0" />
            {t('key.warning')}
          </p>
          <Label htmlFor="cert-export-typed" className="block text-xs">
            {t('key.confirm', { name: label })}
          </Label>
          <Input
            id="cert-export-typed"
            value={typed}
            autoComplete="off"
            onChange={(e) => {
              setTyped(e.target.value)
            }}
          />
        </div>
      ) : (
        <p className="text-xs text-muted-foreground">{t('key.off')}</p>
      )}
      {run.error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {run.error.message}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('cancel')}
        </Button>
        <Button type="submit" disabled={!confirmed || run.isPending}>
          {run.isPending ? t('preparing') : t('download')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export function CertExportDialog({ open, onOpenChange, source, label }: Props) {
  const { t } = useTranslation('certExport')
  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('title')}</DialogTitle>
          <DialogDescription>
            {t('description', { name: label })}
          </DialogDescription>
        </ModalHeader>
        <ExportForm
          source={source}
          label={label}
          onDone={() => {
            onOpenChange(false)
          }}
        />
      </div>
    </ModalShell>
  )
}

// ref: fdd78ccfbc17
