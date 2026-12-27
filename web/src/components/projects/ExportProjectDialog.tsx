import { useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { DownloadGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { StepUpDialog } from '../env/StepUpDialog'
import { isStepUpRequired } from '../../queries/envProtection'
import {
  useProjectArchive,
  useProjectExport,
} from '../../queries/projectExport'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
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
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { activeClient } from '../../lib/cliCommand'

function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

// Secret values need a step-up grant per app, so the dialog walks the
// project's apps in order and retries until the server lets the export through.
export function ExportProjectDialog({
  projectId,
  projectName,
  appNames,
  open: controlledOpen,
  onOpenChange,
}: {
  projectId: string
  projectName: string
  appNames: string[]
  /** Controlled mode: a menu item opens the dialog and no trigger button renders. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const t = useUntypedNamespaceT('projectExport')
  const [innerOpen, setInnerOpen] = useState(false)
  const controlled = controlledOpen !== undefined
  const open = controlled ? controlledOpen : innerOpen
  const setOpen = (next: boolean) => {
    setInnerOpen(next)
    onOpenChange?.(next)
  }
  const [includeSecrets, setIncludeSecrets] = useState(false)
  const [stepIndex, setStepIndex] = useState<number | null>(null)
  const [localError, setLocalError] = useState<string | null>(null)
  const exportMutation = useProjectExport()
  const archive = useProjectArchive()

  const reset = () => {
    setIncludeSecrets(false)
    setStepIndex(null)
    setLocalError(null)
    exportMutation.reset()
    archive.reset()
  }

  const runArchive = () => {
    archive.mutate(projectId, {
      onSuccess: ({ blob, filename }) => {
        saveBlob(blob, filename)
        toast.add({ title: t('done'), type: 'success' })
        setOpen(false)
      },
    })
  }

  const run = (nextStep: number | null) => {
    setLocalError(null)
    exportMutation.mutate(
      { project: projectId, includeSecrets },
      {
        onSuccess: ({ blob, filename }) => {
          setStepIndex(null)
          saveBlob(blob, filename)
          toast.add({ title: t('done'), type: 'success' })
          setOpen(false)
        },
        onError: (error) => {
          if (!isStepUpRequired(error)) {
            setStepIndex(null)
            return
          }
          const next = nextStep ?? 0
          if (next >= appNames.length) {
            setStepIndex(null)
            setLocalError(t('errors.stepUpExhausted'))
            return
          }
          setStepIndex(next)
        },
      },
    )
  }

  const stepApp = stepIndex === null ? undefined : appNames[stepIndex]
  const errorMessage =
    localError ??
    (exportMutation.isError && !isStepUpRequired(exportMutation.error)
      ? exportMutation.error.message
      : (archive.error?.message ?? null))
  const cli = `${activeClient()} apps projects export ${projectName} -o ./${projectName}${
    includeSecrets ? ' --include-secrets' : ''
  }`

  return (
    <>
      <ModalShell
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) reset()
        }}
        size="sm"
        trigger={
          controlled ? null : (
            <DialogTrigger
              render={
                <Button
                  variant="outline"
                  size="sm"
                  disabled={appNames.length === 0}
                />
              }
            >
              <DownloadGlassIcon size="1.4em" aria-hidden="true" />
              {t('trigger')}
            </DialogTrigger>
          )
        }
        focusBody
      >
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('title')}</DialogTitle>
            <DialogDescription>{t('description')}</DialogDescription>
          </ModalHeader>
          <div className="space-y-1 text-sm text-muted-foreground">
            <p>{t('includes')}</p>
            <p>{t('gaps')}</p>
          </div>
          <div className="flex items-start justify-between gap-3 rounded-lg bg-muted/40 px-3 py-2">
            <div className="min-w-0">
              <label
                htmlFor="project-export-secrets"
                className="text-sm font-medium"
              >
                {t('secrets.title')}
              </label>
              <p className="text-xs text-muted-foreground">
                {t('secrets.description')}
              </p>
            </div>
            <Switch
              id="project-export-secrets"
              size="sm"
              checked={includeSecrets}
              onCheckedChange={setIncludeSecrets}
            />
          </div>
          {includeSecrets ? (
            <Alert>
              <TriangleAlertGlassIcon
                className="size-4 text-tone-warning"
                aria-hidden="true"
              />
              <AlertDescription>{t('secrets.warning')}</AlertDescription>
            </Alert>
          ) : null}
          <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-muted/40 px-3 py-2">
            <p className="min-w-0 flex-1 text-xs text-muted-foreground">
              {t('archive.hint')}
            </p>
            <Button
              variant="outline"
              size="sm"
              disabled={archive.isPending}
              onClick={runArchive}
            >
              {archive.isPending ? t('downloading') : t('archive.download')}
            </Button>
          </div>
          {errorMessage ? (
            <p role="alert" className="text-sm text-destructive">
              {errorMessage}
            </p>
          ) : null}
          <Collapsible>
            <CollapsibleTrigger
              className="w-auto"
              render={<Button type="button" variant="outline" size="sm" />}
            >
              {t('cli.show')}
            </CollapsibleTrigger>
            <CollapsiblePanel className="space-y-1 pt-2">
              <p className="text-xs text-muted-foreground">{t('cli.hint')}</p>
              <CommandBlock code={cli} wrap />
            </CollapsiblePanel>
          </Collapsible>
          <ModalFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>
              {t('cancel')}
            </Button>
            <Button
              disabled={exportMutation.isPending}
              onClick={() => run(null)}
            >
              <DownloadGlassIcon size="1.4em" aria-hidden="true" />
              {exportMutation.isPending ? t('downloading') : t('download')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
      <StepUpDialog
        scope={stepApp ? { action: 'export', app: stepApp } : null}
        subject={stepApp}
        description={stepApp ? t('stepUp', { app: stepApp }) : undefined}
        onVerified={() => run((stepIndex ?? 0) + 1)}
        onCancel={() => setStepIndex(null)}
      />
    </>
  )
}
