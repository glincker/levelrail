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
import { useAddTrustedCa, type TrustedCa } from '../../queries/trustedCas'
import { daysLeft, formatDay } from './trustedCaDates'

function AddForm({ onDone }: { onDone: () => void }) {
  const { t, i18n } = useTranslation('trustedCas')
  const add = useAddTrustedCa()
  const [name, setName] = useState('')
  const [pem, setPem] = useState('')
  const [preview, setPreview] = useState<TrustedCa | null>(null)
  const [warnings, setWarnings] = useState<string[]>([])

  // Any edit invalidates the check, so what gets saved is what was shown.
  const edit = (next: () => void) => {
    next()
    setPreview(null)
    add.reset()
  }

  const readFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    const text = await file.text()
    edit(() => {
      setPem(text)
    })
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!pem.trim() || add.isPending) return
    add.mutate(
      { name: name.trim(), pem, dryRun: preview === null },
      {
        onSuccess: (res) => {
          if (res.dry_run) {
            setPreview(res.anchor)
            setWarnings(res.warnings ?? [])
            return
          }
          toast.add({
            title: t('add.saved', { name: res.anchor.name }),
            type: 'success',
          })
          onDone()
        },
      },
    )
  }

  return (
    <form onSubmit={submit} className="space-y-3">
      <div className="space-y-1">
        <Label htmlFor="ca-name">{t('add.name')}</Label>
        <Input
          id="ca-name"
          value={name}
          maxLength={200}
          placeholder={t('add.namePlaceholder')}
          onChange={(e) => {
            edit(() => {
              setName(e.target.value)
            })
          }}
        />
      </div>
      <div className="space-y-1">
        <Label htmlFor="ca-pem">{t('add.pem')}</Label>
        <Textarea
          id="ca-pem"
          value={pem}
          rows={6}
          spellCheck={false}
          className="max-h-48 font-mono text-xs"
          placeholder="-----BEGIN CERTIFICATE-----"
          onChange={(e) => {
            edit(() => {
              setPem(e.target.value)
            })
          }}
        />
      </div>
      <div className="space-y-1">
        <Label htmlFor="ca-file">{t('add.file')}</Label>
        <Input
          id="ca-file"
          type="file"
          accept=".pem,.crt,.cer"
          onChange={(e) => {
            void readFile(e)
          }}
        />
      </div>
      {add.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {add.error.message}
        </p>
      ) : null}
      {preview ? (
        <dl
          role="status"
          className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 rounded-md border border-border bg-muted/40 p-3 text-sm"
        >
          <dt className="text-muted-foreground">{t('add.check')}</dt>
          <dd className="font-medium text-tone-success">{t('add.isCa')}</dd>
          <dt className="text-muted-foreground">{t('columns.subject')}</dt>
          <dd className="break-all">{preview.subject}</dd>
          <dt className="text-muted-foreground">{t('columns.expires')}</dt>
          <dd>
            {formatDay(preview.not_after, i18n.language)}{' '}
            {t('daysLeft', { count: daysLeft(preview.not_after) })}
          </dd>
          <dt className="text-muted-foreground">{t('columns.fingerprint')}</dt>
          <dd className="font-mono text-xs break-all">{preview.fingerprint}</dd>
          {warnings.length > 0 ? (
            <>
              <dt className="text-tone-warning">{t('add.warning')}</dt>
              <dd className="text-tone-warning">{warnings.join('. ')}</dd>
            </>
          ) : null}
        </dl>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t('add.cancel')}
        </Button>
        <Button
          type="submit"
          writeAction
          disabled={!pem.trim() || add.isPending}
        >
          {preview ? t('add.save') : t('add.preview')}
        </Button>
      </DialogFooter>
    </form>
  )
}

export function AddTrustedCaDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('trustedCas')
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('add.title')}</DialogTitle>
          <DialogDescription>{t('add.description')}</DialogDescription>
        </DialogHeader>
        <AddForm
          onDone={() => {
            onOpenChange(false)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}

// ref: 8b6fe373ddad
