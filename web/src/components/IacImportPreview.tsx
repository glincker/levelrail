import { useRef, useState } from 'react'
import type { ChangeEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useTextFilePick } from '../hooks/useTextFilePick'
import {
  CodeGlassIcon,
  PencilGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import {
  IacIssuesError,
  useApplyIac,
  useExportIac,
  usePlanIac,
} from '../queries/iac'
import { IacPlanView, IacResultView } from './IacPlanView'
import { activeClient } from '../lib/cliCommand'

interface IacImportPreviewProps {
  name: string
  /** Set when a menu owns the dialog, so no trigger button renders. */
  control?: { open: boolean; onOpenChange: (open: boolean) => void }
}

// Apply is offered only for the previewed text, pinned to that plan's hash.
export function IacImportPreview({ name, control }: IacImportPreviewProps) {
  const { t } = useTranslation('settingsIac')
  const planIac = usePlanIac()
  const applyIac = useApplyIac()
  const exportIac = useExportIac()
  const picker = useTextFilePick()
  const [ownOpen, setOwnOpen] = useState(false)
  const [text, setText] = useState('')
  const [fileName, setFileName] = useState('pasted.yaml')
  const uploadRef = useRef<HTMLInputElement>(null)
  const error = exportIac.error ?? planIac.error ?? applyIac.error
  const plan = planIac.data
  const summary = plan?.summary
  const canApply =
    !!plan?.hash &&
    !!summary &&
    summary.error === 0 &&
    summary.create + summary.update + summary.delete > 0
  const [confirming, setConfirming] = useState(false)
  // Changes to anything but this page's own resource are confirmed first.
  const others = (plan?.changes ?? []).filter(
    (c) =>
      c.action !== 'noop' &&
      (c.name !== name || !['App', 'Database', 'Node'].includes(c.kind)),
  )
  const stale = applyIac.error?.status === 409
  const applyOff = applyIac.error?.code === 'apply_disabled'

  function apply() {
    setConfirming(false)
    applyIac.mutate({
      files: [{ name: fileName, content: text }],
      expected_plan_hash: plan?.hash,
    })
  }

  function resetPlan() {
    setConfirming(false)
    planIac.reset()
    applyIac.reset()
  }

  function runPreview() {
    setConfirming(false)
    applyIac.reset()
    planIac.mutate({ files: [{ name: fileName, content: text }] })
  }

  // The export is the same document apply reads, so editing it is a safe round trip.
  function loadCurrent() {
    exportIac.mutate(
      { app: name, includeEnvValues: true },
      {
        onSuccess: (res) => {
          setText(res.files.map((f) => f.content).join('---\n'))
          setFileName(`${name}.yaml`)
          resetPlan()
        },
      },
    )
  }

  async function onUpload(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    const content = await picker.read(file)
    if (content === null) return
    setText(content)
    setFileName(file.name)
    resetPlan()
  }

  return (
    <>
      {control ? null : (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => setOwnOpen(true)}
        >
          <UploadGlassIcon className="size-4" aria-hidden="true" />
          {t('iacImport.button')}
        </Button>
      )}
      <ModalShell
        open={control?.open ?? ownOpen}
        onOpenChange={control?.onOpenChange ?? setOwnOpen}
        size="md"
        focusBody
      >
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('iacImport.dialogTitle', { name })}</DialogTitle>
            <DialogDescription>
              {t('iacImport.dialogDescription')}
            </DialogDescription>
          </ModalHeader>
          <div className="space-y-2">
            <Label htmlFor="iac-import-yaml">{t('iacImport.textLabel')}</Label>
            <Textarea
              id="iac-import-yaml"
              className="max-h-[50vh] min-h-32 font-mono text-xs"
              value={text}
              placeholder={t('iacImport.placeholder')}
              spellCheck={false}
              onChange={(e) => {
                setText(e.target.value)
                setFileName('pasted.yaml')
                resetPlan()
              }}
            />
            <div className="flex flex-wrap items-center gap-2">
              <Button
                type="button"
                size="sm"
                disabled={!text.trim() || planIac.isPending}
                onClick={runPreview}
              >
                <CodeGlassIcon className="size-4" aria-hidden="true" />
                {planIac.isPending
                  ? t('iacImport.previewing')
                  : t('iacImport.preview')}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={exportIac.isPending}
                onClick={loadCurrent}
              >
                <PencilGlassIcon className="size-4" aria-hidden="true" />
                {t('iacImport.loadCurrent')}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => uploadRef.current?.click()}
              >
                <UploadGlassIcon className="size-4" aria-hidden="true" />
                {t('iacImport.upload')}
              </Button>
              <input
                ref={uploadRef}
                type="file"
                accept=".yaml,.yml,text/yaml"
                className="sr-only"
                aria-label={t('iacImport.uploadLabel')}
                tabIndex={-1}
                onChange={(e) => void onUpload(e)}
              />
            </div>
            {picker.error ? (
              <p role="alert" className="text-sm text-tone-danger">
                {picker.error}
              </p>
            ) : null}
          </div>
          <div aria-live="polite" className="space-y-2">
            {error instanceof IacIssuesError ? (
              <ul
                role="alert"
                className="space-y-1 font-mono text-sm text-tone-danger"
              >
                {error.issues.map((i) => (
                  <li key={`${i.file}:${i.line}:${i.message}`}>
                    {i.file}:{i.line}: {i.message}
                    {i.path ? ` (${i.path})` : ''}
                  </li>
                ))}
              </ul>
            ) : error ? (
              <p role="alert" className="text-sm text-tone-danger">
                {applyOff ? t('iacStudio.applyDisabled') : error.message}
              </p>
            ) : applyIac.data ? (
              <>
                <p role="status" className="text-sm text-foreground">
                  {t('iacImport.applied', {
                    applied: applyIac.data.applied,
                    failed: applyIac.data.failed,
                  })}
                </p>
                <IacResultView results={applyIac.data.results} />
              </>
            ) : plan ? (
              <IacPlanView plan={plan} />
            ) : null}
          </div>
          <p className="text-xs text-muted-foreground">
            {t('iacImport.cliNote')}{' '}
            <code className="rounded bg-muted px-1 py-0.5 font-mono">
              {activeClient()} apply -f {fileName}
            </code>
          </p>
          {confirming ? (
            <div role="alert" className="space-y-1 text-sm">
              <p>{t('iacImport.confirmOthers', { name })}</p>
              <ul className="font-mono text-xs">
                {others.map((c) => (
                  <li key={`${c.kind}/${c.scope}/${c.name}/${c.action}`}>
                    {t(`iacStudio.planAction.${c.action}`)}: {c.kind}/{c.name}
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          {canApply && !applyIac.data && !applyOff ? (
            <ModalFooter>
              {stale ? (
                <Button type="button" onClick={runPreview}>
                  {t('iacImport.previewAgain')}
                </Button>
              ) : (
                <>
                  {confirming ? (
                    <Button
                      type="button"
                      variant="ghost"
                      onClick={() => setConfirming(false)}
                    >
                      {t('iacImport.cancel')}
                    </Button>
                  ) : null}
                  <Button
                    type="button"
                    disabled={applyIac.isPending}
                    onClick={() => {
                      if (others.length > 0 && !confirming) setConfirming(true)
                      else apply()
                    }}
                  >
                    {applyIac.isPending
                      ? t('iacImport.applying')
                      : confirming
                        ? t('iacImport.confirmApply')
                        : t('iacImport.apply')}
                  </Button>
                </>
              )}
            </ModalFooter>
          ) : null}
        </div>
      </ModalShell>
    </>
  )
}
