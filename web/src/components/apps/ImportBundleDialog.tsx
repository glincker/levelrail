import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { ImportGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { UploadStatus } from '../UploadStatus'
import { importBundle, type BundleImportResult } from '../../queries/appBundle'

function ImportedBundle({ result }: { result: BundleImportResult }) {
  const { t } = useTranslation('compose')
  return (
    <div role="status" className="flex flex-col gap-1 text-sm">
      <p className="font-medium">
        {t('bundleImport.done', { app: result.app })}
      </p>
      {result.secrets_to_set?.length ? (
        <p className="break-words">
          {t('bundleImport.secrets', {
            names: result.secrets_to_set.join(', '),
          })}
        </p>
      ) : null}
      {result.warnings?.map((w) => (
        <p key={w} className="break-words text-warning">
          {w}
        </p>
      ))}
    </div>
  )
}

// Import is always previewed first: the plan comes from a dry run, and only
// the reviewed file is sent again. Services land stopped.
export default function ImportBundleDialog() {
  const { t } = useTranslation('compose')
  const [open, setOpen] = useState(false)
  const [file, setFile] = useState<File | null>(null)
  const [name, setName] = useState('')
  const [plan, setPlan] = useState<BundleImportResult | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  // Stays open after import so the secrets still to set are not lost with a toast.
  const [done, setDone] = useState<BundleImportResult | null>(null)

  const [percent, setPercent] = useState(0)
  const sending = useRef<AbortController | null>(null)
  useEffect(() => () => sending.current?.abort(), [])

  function cancel() {
    sending.current?.abort()
    setBusy(false)
  }

  function reset() {
    cancel()
    setFile(null)
    setPlan(null)
    setDone(null)
    setError('')
  }

  async function run(dryRun: boolean) {
    if (!file) return
    const ctrl = new AbortController()
    sending.current = ctrl
    setBusy(true)
    setPercent(0)
    setError('')
    try {
      const res = await importBundle(
        file,
        name.trim(),
        dryRun,
        (fraction) => setPercent(Math.floor(fraction * 100)),
        ctrl.signal,
      )
      if (ctrl.signal.aborted) return
      if (dryRun) {
        setPlan(res)
      } else {
        setDone(res)
      }
    } catch (e) {
      if (ctrl.signal.aborted) return
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      if (sending.current === ctrl) setBusy(false)
    }
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) reset()
      }}
      size="sm"
      trigger={
        <DialogTrigger render={<Button variant="outline" size="sm" />}>
          <ImportGlassIcon size="1.4em" aria-hidden="true" />
          {t('bundleImport.open')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('bundleImport.title')}</DialogTitle>
          <DialogDescription>{t('bundleImport.description')}</DialogDescription>
        </ModalHeader>
        {done ? (
          <ImportedBundle result={done} />
        ) : (
          <div className="flex flex-col gap-3">
            <Input
              type="file"
              accept=".tar,application/x-tar"
              aria-label={t('bundleImport.file')}
              onChange={(e) => {
                setFile(e.target.files?.[0] ?? null)
                setPlan(null)
              }}
            />
            <Input
              value={name}
              placeholder={t('bundleImport.namePlaceholder')}
              aria-label={t('bundleImport.name')}
              onChange={(e) => {
                setName(e.target.value)
                setPlan(null)
              }}
            />
            {plan ? (
              <div className="flex flex-col gap-1 text-sm">
                <p className="font-medium">
                  {t('bundleImport.plan', {
                    app: plan.app,
                    count: plan.services.length,
                  })}
                </p>
                <ul className="text-muted-foreground">
                  {plan.services.map((s) => (
                    <li key={s.name} className="break-all">
                      {s.name} {s.image}
                    </li>
                  ))}
                </ul>
                {plan.secrets_to_set?.length ? (
                  <p className="text-muted-foreground">
                    {t('bundleImport.secrets', {
                      names: plan.secrets_to_set.join(', '),
                    })}
                  </p>
                ) : null}
                {plan.warnings?.map((w) => (
                  <p key={w} className="text-warning">
                    {w}
                  </p>
                ))}
              </div>
            ) : null}
            {busy ? (
              <UploadStatus
                percent={percent}
                sending={t('bundleImport.progress', { percent })}
                processing={t('bundleImport.processing')}
              />
            ) : null}
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
        )}
        <ModalFooter>
          {busy ? (
            <Button variant="outline" onClick={cancel}>
              {t('bundleImport.cancel')}
            </Button>
          ) : null}
          {done ? (
            <Button
              render={<Link to="/apps/$name" params={{ name: done.app }} />}
              onClick={() => {
                setOpen(false)
                reset()
              }}
            >
              {done.app}
            </Button>
          ) : plan ? (
            <Button disabled={busy} onClick={() => void run(false)}>
              {t('bundleImport.confirm')}
            </Button>
          ) : (
            <Button disabled={busy || !file} onClick={() => void run(true)}>
              {t('bundleImport.preview')}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
