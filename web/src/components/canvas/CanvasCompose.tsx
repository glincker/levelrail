import { useEffect, useId, useRef, useState, type DragEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { FileGlassIcon, UploadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../../lib/apiError'
import {
  useCreateComposeStack,
  useRunComposePreview,
} from '../../queries/composePreviewRun'
import { projectTopologyKeys } from '../../queries/projectTopology'
import { cn } from '@/lib/utils'
import type { ComposePreview } from '../../types/compose'

export interface ComposeStaged {
  name: string
  yaml: string
  preview: ComposePreview
}

const YAML_FILE = /\.ya?ml$/i

// A compose file is small text; the cap stops a wrong pick from freezing the box.
const parsedCap = Number(import.meta.env.VITE_COMPOSE_FILE_MAX_BYTES)
const MAX_COMPOSE_BYTES =
  Number.isFinite(parsedCap) && parsedCap > 0 ? Math.floor(parsedCap) : 262144

// Step one: paste or drop a compose file, preview it through the server parser.
export function CanvasComposeDialog({
  open,
  onOpenChange,
  defaultName,
  onStaged,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  defaultName: string
  onStaged: (staged: ComposeStaged) => void
}) {
  const { t } = useTranslation('canvas')
  const uid = useId()
  const fileRef = useRef<HTMLInputElement>(null)
  const [name, setName] = useState(defaultName)
  const [yaml, setYaml] = useState('')
  const [over, setOver] = useState(false)
  const [fileError, setFileError] = useState<string | null>(null)
  const [errors, setErrors] = useState<string[]>([])
  const run = useRunComposePreview()

  const readFile = async (file: File | undefined) => {
    if (!file) return
    if (!YAML_FILE.test(file.name)) {
      setFileError(t('compose.fileType'))
      return
    }
    if (file.size > MAX_COMPOSE_BYTES) {
      setFileError(
        t('compose.fileTooLarge', { kb: Math.round(MAX_COMPOSE_BYTES / 1024) }),
      )
      return
    }
    setFileError(null)
    setYaml(await file.text())
  }

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    void readFile(e.dataTransfer.files[0])
  }

  const preview = () => {
    setErrors([])
    run.mutate(yaml, {
      onSuccess: (result) => {
        if (!result.valid || result.services.length === 0) {
          setErrors(
            result.errors?.length ? result.errors : [t('compose.noServices')],
          )
          return
        }
        onStaged({ name: name.trim(), yaml, preview: result })
        onOpenChange(false)
      },
      onError: (err) => setErrors([err.message]),
    })
  }

  const failure =
    errors.length > 0 ? errors : run.error ? [run.error.message] : []

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <form
          className="space-y-3"
          noValidate
          onSubmit={(e) => {
            e.preventDefault()
            if (yaml.trim() && name.trim()) preview()
          }}
        >
          <DialogHeader>
            <DialogTitle>{t('compose.title')}</DialogTitle>
            <DialogDescription>{t('compose.description')}</DialogDescription>
          </DialogHeader>
          <Field>
            <FieldLabel htmlFor={`${uid}-name`}>{t('compose.name')}</FieldLabel>
            <Input
              id={`${uid}-name`}
              value={name}
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${uid}-yaml`}>{t('compose.yaml')}</FieldLabel>
            <div
              onDragOver={(e) => {
                e.preventDefault()
                setOver(true)
              }}
              onDragLeave={() => setOver(false)}
              onDrop={onDrop}
              className={cn(
                'rounded-lg border border-dashed border-border',
                over && 'border-ring bg-muted/40',
              )}
            >
              <Textarea
                id={`${uid}-yaml`}
                value={yaml}
                rows={10}
                spellCheck={false}
                placeholder={t('compose.placeholder')}
                aria-describedby={failure.length > 0 ? `${uid}-err` : undefined}
                aria-invalid={failure.length > 0}
                className="font-mono text-xs"
                onChange={(e) => setYaml(e.target.value)}
              />
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <input
                ref={fileRef}
                type="file"
                accept=".yml,.yaml"
                className="sr-only"
                tabIndex={-1}
                aria-label={t('compose.file')}
                onChange={(e) => {
                  void readFile(e.target.files?.[0])
                  e.target.value = ''
                }}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => fileRef.current?.click()}
              >
                <UploadGlassIcon className="size-4" aria-hidden="true" />
                {t('compose.chooseFile')}
              </Button>
              <span className="text-xs text-muted-foreground">
                {t('compose.dropHint')}
              </span>
            </div>
            {fileError ? (
              <p role="alert" className="text-xs text-destructive">
                {fileError}
              </p>
            ) : null}
          </Field>
          {failure.length > 0 ? (
            <ul
              id={`${uid}-err`}
              role="alert"
              className="space-y-1 text-xs text-destructive"
            >
              {failure.map((line) => (
                <li key={line}>{line}</li>
              ))}
            </ul>
          ) : null}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t('compose.cancel')}
            </Button>
            <Button
              type="submit"
              disabled={!yaml.trim() || !name.trim() || run.isPending}
            >
              {run.isPending ? t('compose.previewing') : t('compose.preview')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// Step two: the ghosts are on the map; this list is the review before Create.
export function CanvasComposeReview({
  staged,
  projectId,
  onClose,
}: {
  staged: ComposeStaged
  projectId: string
  onClose: () => void
}) {
  const { t } = useTranslation('canvas')
  const queryClient = useQueryClient()
  const uid = useId()
  const nameRef = useRef<HTMLInputElement>(null)
  const deploy = useCreateComposeStack()
  const [error, setError] = useState<string | null>(null)
  const [name, setName] = useState(staged.name)
  const [taken, setTaken] = useState(false)
  const { preview } = staged
  const notes = [
    ...(preview.warnings ?? []),
    ...(preview.notices ?? []).map((n) => n.message),
  ]

  useEffect(() => {
    if (taken) nameRef.current?.focus()
  }, [taken])

  const create = () => {
    setError(null)
    deploy.mutate(
      { name: name.trim(), composeYaml: staged.yaml, projectId },
      {
        onSuccess: () => {
          void queryClient.invalidateQueries({
            queryKey: projectTopologyKeys.all,
          })
          toast.add({ title: t('compose.created'), type: 'success' })
          onClose()
        },
        onError: (err) => {
          if (err instanceof ApiError && err.status === 409) {
            setTaken(true)
            setError(t('compose.nameTaken', { name: name.trim() }))
            return
          }
          setError(err.message)
        },
      },
    )
  }

  return (
    <section
      aria-label={t('compose.reviewLabel')}
      className="shrink-0 space-y-2 rounded-xl border border-dashed border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center gap-2">
        <FileGlassIcon className="size-4" aria-hidden="true" />
        <h2 className="text-sm font-medium">
          {t('compose.reviewTitle', { count: preview.services.length })}
        </h2>
        <span className="text-xs text-muted-foreground">
          {t('compose.notCreated')}
        </span>
        <div className="ml-auto flex items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={deploy.isPending}
            onClick={onClose}
          >
            {t('compose.cancel')}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={deploy.isPending || !name.trim()}
            onClick={create}
          >
            {deploy.isPending ? t('compose.creating') : t('compose.create')}
          </Button>
        </div>
      </div>
      <ul className="max-h-40 divide-y divide-border overflow-y-auto text-xs">
        {preview.services.map((svc) => {
          const facts = [
            svc.image ?? (svc.build ? t('compose.build') : ''),
            svc.port ? t('compose.port', { port: svc.port }) : '',
            ...(svc.volumes ?? []),
            ...(svc.bind_mounts ?? []),
          ].filter(Boolean)
          return (
            <li key={svc.key} className="flex flex-wrap gap-x-3 py-1">
              <span className="font-medium">{svc.key}</span>
              <span className="min-w-0 break-all text-muted-foreground">
                {facts.join(' · ')}
              </span>
              {svc.depends_on?.length ? (
                <span className="text-muted-foreground">
                  {t('compose.dependsOn', { list: svc.depends_on.join(', ') })}
                </span>
              ) : null}
            </li>
          )
        })}
      </ul>
      {notes.length > 0 ? (
        <ul className="space-y-0.5 text-xs text-muted-foreground">
          {notes.map((line) => (
            <li key={line}>{line}</li>
          ))}
        </ul>
      ) : null}
      {taken ? (
        <Field>
          <FieldLabel htmlFor={`${uid}-new-name`}>
            {t('compose.newName')}
          </FieldLabel>
          <Input
            id={`${uid}-new-name`}
            ref={nameRef}
            value={name}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
      ) : null}
      {error ? (
        <p role="alert" className="text-xs text-destructive">
          {error}
        </p>
      ) : null}
    </section>
  )
}

// ref: b991e65d3e7c
