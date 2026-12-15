import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import {
  isNotFoundCode,
  useBackupTarget,
  type BackupTargetInput,
  type R2Bucket,
  type R2Plan,
} from '../../../queries/cloudflareR2'
import { R2PlanView } from './R2PlanView'
import { r2ErrorMessage } from './r2Model'

export function BackupTargetSheet({
  bucket,
  onClose,
  onHidden,
}: Readonly<{
  bucket: R2Bucket
  onClose: () => void
  onHidden: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const save = useBackupTarget()
  const [name, setName] = useState(`r2-${bucket.name}`)
  const [accessKey, setAccessKey] = useState('')
  const [secret, setSecret] = useState('')
  const [encrypt, setEncrypt] = useState(true)
  const [plan, setPlan] = useState<R2Plan | null>(null)
  const [error, setError] = useState('')
  const ready = name.trim() !== '' && accessKey.trim() !== '' && secret !== ''
  const body = (dry_run: boolean): BackupTargetInput & { bucket: string } => ({
    bucket: bucket.name,
    name: name.trim(),
    access_key_id: accessKey.trim(),
    secret_access_key: secret,
    encrypt_dumps: encrypt,
    dry_run,
  })
  const touch = () => {
    setPlan(null)
    setError('')
  }
  // Hidden targets mean the user may not see this feature at all.
  const fail = (err: unknown) => {
    if (isNotFoundCode(err)) {
      onHidden()
      onClose()
      return
    }
    setError(r2ErrorMessage(err, t))
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready) return
    setError('')
    if (!plan) {
      save.mutate(body(true), {
        onSuccess: (r) => setPlan(r as R2Plan),
        onError: fail,
      })
      return
    }
    save.mutate(body(false), {
      onSuccess: () => {
        // Keys are write only, so nothing of them is kept once the sheet closes.
        setAccessKey('')
        setSecret('')
        toast.add({ type: 'success', title: t('r2.backupSaved') })
        onClose()
      },
      onError: fail,
    })
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('r2.backupTitle')}</SheetTitle>
          <SheetDescription>
            {t('r2.backupBody', { name: bucket.name })}
          </SheetDescription>
        </SheetHeader>
        <form
          onSubmit={submit}
          className="grid gap-3 px-4 pb-4"
          autoComplete="off"
        >
          <label className="grid gap-1 text-sm">
            {t('r2.targetName')}
            <Input
              value={name}
              autoComplete="off"
              onChange={(e) => {
                setName(e.target.value)
                touch()
              }}
            />
          </label>
          <label className="grid gap-1 text-sm">
            <span>
              {t('r2.accessKey')}{' '}
              <span className="text-xs text-muted-foreground">
                {t('r2.writeOnly')}
              </span>
            </span>
            <Input
              value={accessKey}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => {
                setAccessKey(e.target.value)
                touch()
              }}
            />
          </label>
          <label className="grid gap-1 text-sm">
            <span>
              {t('r2.secretKey')}{' '}
              <span className="text-xs text-muted-foreground">
                {t('r2.writeOnly')}
              </span>
            </span>
            <Input
              type="password"
              value={secret}
              className="font-mono"
              autoComplete="new-password"
              spellCheck={false}
              onChange={(e) => {
                setSecret(e.target.value)
                touch()
              }}
            />
          </label>
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={encrypt}
              onCheckedChange={(v) => {
                setEncrypt(v === true)
                touch()
              }}
            />
            {t('r2.encrypt')}
          </label>
          {plan ? (
            <div role="status" className="grid gap-2">
              <R2PlanView result={plan} />
              <p className="text-sm">
                {t('r2.backupPlan', { name: name.trim() })}
              </p>
            </div>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <SheetFooter className="flex-row justify-end p-0">
            <Button type="button" variant="ghost" onClick={onClose}>
              {t('cancel')}
            </Button>
            <Button type="submit" disabled={!ready || save.isPending}>
              {plan ? t('r2.backupApply') : t('r2.preview')}
            </Button>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  )
}

// ref: 65710bdfb79c
