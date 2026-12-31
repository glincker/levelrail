import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  isNotFoundCode,
  useStorageDestination,
  type R2Bucket,
  type R2Plan,
  type R2StorageCreated,
} from '../../../queries/cloudflareR2'
import { ApiError } from '../../../lib/apiError'
import { R2PlanView } from './R2PlanView'
import { r2ErrorMessage } from './r2Model'

export function StorageDestinationDialog({
  bucket,
  onClose,
  onHidden,
}: Readonly<{
  bucket: R2Bucket
  onClose: () => void
  onHidden: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const save = useStorageDestination()
  const [name, setName] = useState(`r2-${bucket.name}`)
  const [plan, setPlan] = useState<R2Plan | null>(null)
  const [done, setDone] = useState<R2StorageCreated | null>(null)
  const [error, setError] = useState('')
  const ready = name.trim() !== ''
  const fail = (err: unknown) => {
    // Hidden targets mean the user may not see this feature at all.
    if (isNotFoundCode(err)) {
      onHidden()
      onClose()
      return
    }
    setError(
      err instanceof ApiError && err.status === 501
        ? t('r2.storageUnsupported')
        : r2ErrorMessage(err, t),
    )
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready) return
    setError('')
    const input = { bucket: bucket.name, name: name.trim() }
    if (!plan) {
      save.mutate(
        { ...input, dry_run: true },
        { onSuccess: (r) => setPlan(r as R2Plan), onError: fail },
      )
      return
    }
    save.mutate(
      { ...input, dry_run: false },
      { onSuccess: (r) => setDone(r as R2StorageCreated), onError: fail },
    )
  }
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      expandable={false}
      keepOpenOnOutsidePress
      focusBody
      title={t('r2.storageTitle')}
      subtitle={t('r2.storageBody', { name: bucket.name })}
    >
      {done ? (
        <div role="status" className="grid gap-2 text-sm">
          <p>{t('r2.storageSaved', { name: done.destination.name })}</p>
          {done.test.ok ? null : (
            <p className="text-destructive">
              {t('r2.storageTestFailed', {
                message: done.test.message ?? '',
              })}
            </p>
          )}
          <Link to="/settings/storage" className="w-fit underline">
            {t('r2.storageLink')}
          </Link>
        </div>
      ) : (
        <form onSubmit={submit} className="grid gap-3" autoComplete="off">
          <label className="grid gap-1 text-sm">
            {t('r2.storageName')}
            <Input
              value={name}
              autoComplete="off"
              onChange={(e) => {
                setName(e.target.value)
                setPlan(null)
                setError('')
              }}
            />
          </label>
          {plan ? (
            <div role="status" className="grid gap-2">
              <R2PlanView result={plan} />
              <p className="text-sm">
                {t('r2.storagePlan', { name: name.trim() })}
              </p>
            </div>
          ) : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <ModalFooter>
            <Button type="button" variant="ghost" onClick={onClose}>
              {t('cancel')}
            </Button>
            <Button type="submit" disabled={!ready || save.isPending}>
              {plan ? t('r2.storageApply') : t('r2.preview')}
            </Button>
          </ModalFooter>
        </form>
      )}
    </ModalShell>
  )
}
