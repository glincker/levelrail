import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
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
import { useCreateBucket, type R2Plan } from '../../../queries/cloudflareR2'
import {
  bucketNameProblem,
  chipClass,
  defaultBucketName,
  LOCATIONS,
  r2ErrorMessage,
  STORAGE_CLASSES,
} from './r2Model'

export function CreateBucketSheet({
  onClose,
}: Readonly<{ onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const create = useCreateBucket()
  const [name, setName] = useState(() =>
    defaultBucketName(window.location.hostname),
  )
  // An empty location lets Cloudflare pick the closest region.
  const [location, setLocation] = useState('')
  const [storageClass, setStorageClass] = useState<string>(STORAGE_CLASSES[0])
  const [plan, setPlan] = useState<R2Plan | null>(null)
  const [error, setError] = useState('')
  const problem = bucketNameProblem(name)
  const body = (dry_run: boolean) => ({
    name,
    location: location || undefined,
    storage_class: storageClass,
    dry_run,
  })
  const touch = () => {
    setPlan(null)
    setError('')
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (problem) return
    setError('')
    if (!plan) {
      create.mutate(body(true), {
        onSuccess: (r) => setPlan(r as R2Plan),
        onError: (err) => setError(r2ErrorMessage(err, t)),
      })
      return
    }
    create.mutate(body(false), {
      onSuccess: () => {
        toast.add({ type: 'success', title: t('r2.created') })
        onClose()
      },
      onError: (err) => setError(r2ErrorMessage(err, t)),
    })
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('r2.createTitle')}</SheetTitle>
          <SheetDescription>{t('r2.createBody')}</SheetDescription>
        </SheetHeader>
        <form onSubmit={submit} className="grid gap-3 px-4 pb-4">
          <label className="grid gap-1 text-sm">
            {t('r2.name')}
            <Input
              value={name}
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              aria-invalid={problem !== null}
              aria-describedby="r2-name-hint"
              onChange={(e) => {
                setName(e.target.value)
                touch()
              }}
            />
          </label>
          <p
            id="r2-name-hint"
            className={
              problem
                ? 'text-xs text-destructive'
                : 'text-xs text-muted-foreground'
            }
          >
            {problem ? t(`r2.nameProblem.${problem}`) : t('r2.nameRules')}
          </p>
          <div
            role="group"
            aria-label={t('r2.locationLabel')}
            className="flex flex-wrap items-center gap-1.5"
          >
            <span className="text-sm">{t('r2.locationLabel')}</span>
            {['', ...LOCATIONS].map((l) => (
              <button
                key={l || 'auto'}
                type="button"
                aria-pressed={location === l}
                className={chipClass(location === l)}
                onClick={() => {
                  setLocation(l)
                  touch()
                }}
              >
                {l ? t(`r2.location.${l}`, l) : t('r2.locationAuto')}
              </button>
            ))}
          </div>
          <div
            role="group"
            aria-label={t('r2.classLabel')}
            className="flex flex-wrap items-center gap-1.5"
          >
            <span className="text-sm">{t('r2.classLabel')}</span>
            {STORAGE_CLASSES.map((c) => (
              <button
                key={c}
                type="button"
                aria-pressed={storageClass === c}
                className={chipClass(storageClass === c)}
                onClick={() => {
                  setStorageClass(c)
                  touch()
                }}
              >
                {t(`r2.class.${c}`)}
              </button>
            ))}
          </div>
          {plan ? (
            <p role="status" className="text-sm">
              {t('r2.createPlan', { name })}
            </p>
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
            <Button
              type="submit"
              disabled={problem !== null || create.isPending}
            >
              {plan ? t('r2.create') : t('r2.preview')}
            </Button>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  )
}

// ref: d965265fb4e2
