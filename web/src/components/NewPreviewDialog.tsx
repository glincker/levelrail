import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  FolderGlassIcon,
  ImageGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { Progress } from '@/components/ui/progress'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../lib/apiError'
import { formatBytes } from '../lib/format'
import { imagePreviewShape, splitSecretFiles } from '../lib/previewSource'
import type { DropSelection } from '../lib/zipSite'
import { useComposeStack } from '../queries/composeStack'
import {
  useCreateFolderPreview,
  type FolderPreviewStage,
} from '../queries/folderPreview'
import { useGitSource } from '../queries/gitSources'
import { useCreateImagePreview } from '../queries/previewEnvironments'
import { usePreviewPolicy } from '../queries/previewPolicy'
import type { FolderPreviewBuild } from '../types/branchDeploy'
import { SiteDropZone } from './dropdeploy/SiteDropZone'

type Source = 'folder' | 'images'

const NAME_PATTERN = /^[A-Za-z0-9._/-]{1,200}$/
const BUILDS: FolderPreviewBuild[] = ['', 'dockerfile', 'railpack', 'static']

function errorText(error: Error, fallback: string): string {
  return error instanceof ApiError && error.status > 0
    ? error.message
    : fallback
}

function FormError({ error, fallback }: { error: Error; fallback: string }) {
  return (
    <Alert variant="destructive" role="alert">
      <CircleAlertGlassIcon size="1.4em" aria-hidden="true" />
      <AlertDescription>{errorText(error, fallback)}</AlertDescription>
    </Alert>
  )
}

function FolderPreviewForm({
  appName,
  grouped,
  onClose,
}: {
  appName: string
  grouped: boolean
  onClose: () => void
}) {
  const { t } = useTranslation('branchDeploys')
  const [selection, setSelection] = useState<DropSelection | null>(null)
  const [leftOut, setLeftOut] = useState(0)
  const [empty, setEmpty] = useState(false)
  const [name, setName] = useState('try')
  const [build, setBuild] = useState<FolderPreviewBuild>('')
  const [stage, setStage] = useState<FolderPreviewStage>('packing')
  const [progress, setProgress] = useState(0)
  const create = useCreateFolderPreview(appName)
  const nameInvalid = !NAME_PATTERN.test(name.trim())
  const buildLabel: Record<FolderPreviewBuild, string> = {
    '': t('create.buildApp'),
    dockerfile: t('create.buildDockerfile'),
    railpack: t('create.buildDetect'),
    static: t('create.buildStatic'),
  }
  const stageLabel = {
    packing: t('create.stage.packing'),
    uploading: t('create.stage.uploading'),
    starting: t('create.stage.starting'),
  }[stage]

  function onSelect(next: DropSelection | null) {
    create.reset()
    let left = 0
    let picked = next
    if (next?.kind === 'folder') {
      const split = splitSecretFiles(next.files)
      left = split.left.length
      picked =
        split.kept.length > 0
          ? {
              ...next,
              files: split.kept,
              bytes: split.kept.reduce((n, f) => n + f.file.size, 0),
            }
          : null
    }
    setLeftOut(left)
    setEmpty(picked === null)
    setSelection(picked)
  }

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!selection || nameInvalid || create.isPending) return
        setStage('packing')
        setProgress(0)
        create.mutate(
          {
            name: name.trim(),
            build: grouped ? '' : build,
            selection,
            onStage: setStage,
            onProgress: setProgress,
          },
          {
            onSuccess: () => {
              toast.add({ title: t('create.folderStarted'), type: 'success' })
              onClose()
            },
          },
        )
      }}
    >
      <SiteDropZone
        onSelect={onSelect}
        disabled={create.isPending}
        hint={t('create.folderHint')}
      />
      {selection ? (
        <p className="text-sm text-foreground" aria-live="polite">
          {selection.kind === 'folder'
            ? t('create.selectedFolder', {
                name: selection.label,
                files: selection.files.length,
                size: formatBytes(selection.bytes),
              })
            : t('create.selectedZip', {
                name: selection.label,
                size: formatBytes(selection.bytes),
              })}
        </p>
      ) : null}
      {leftOut > 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('create.secretsLeftOut', { files: leftOut })}
        </p>
      ) : null}
      {empty ? (
        <p role="alert" className="text-sm text-destructive">
          {t('create.empty')}
        </p>
      ) : null}
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="new-preview-name">{t('create.name')}</FieldLabel>
          <Input
            id="new-preview-name"
            value={name}
            disabled={create.isPending}
            aria-invalid={nameInvalid}
            onChange={(e) => setName(e.target.value)}
          />
          <FieldHint>
            {nameInvalid ? t('create.nameInvalid') : t('create.nameHint')}
          </FieldHint>
        </Field>
        {grouped ? null : (
          <Field>
            <FieldLabel htmlFor="new-preview-build">
              {t('create.build')}
            </FieldLabel>
            <NativeSelect
              id="new-preview-build"
              value={build}
              disabled={create.isPending}
              onChange={(e) => setBuild(e.target.value as FolderPreviewBuild)}
            >
              {BUILDS.map((b) => (
                <option key={b} value={b}>
                  {buildLabel[b]}
                </option>
              ))}
            </NativeSelect>
          </Field>
        )}
      </div>
      {create.isPending ? (
        <Progress
          value={stage === 'uploading' ? Math.round(progress * 100) : null}
          aria-label={stageLabel}
        >
          <span className="text-xs text-muted-foreground">{stageLabel}</span>
        </Progress>
      ) : null}
      {create.isError ? (
        <FormError error={create.error} fallback={t('create.error')} />
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('create.cancel')}
        </Button>
        <Button
          type="submit"
          disabled={!selection || nameInvalid || create.isPending}
        >
          {create.isPending ? stageLabel : t('create.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function ImageFields({
  keys,
  running,
  values,
  disabled,
  onChange,
}: {
  keys: string[]
  running: Record<string, string>
  values: Record<string, string>
  disabled: boolean
  onChange: (key: string, value: string) => void
}) {
  return (
    <div className="grid gap-3">
      {keys.map((key) => (
        <Field key={key}>
          <FieldLabel htmlFor={`new-preview-image-${key}`}>{key}</FieldLabel>
          <Input
            id={`new-preview-image-${key}`}
            className="font-mono"
            value={values[key] ?? ''}
            placeholder={running[key]}
            disabled={disabled}
            onChange={(e) => onChange(key, e.target.value)}
          />
        </Field>
      ))}
    </div>
  )
}

function ImagePreviewForm({
  appName,
  onClose,
}: {
  appName: string
  onClose: () => void
}) {
  const { t } = useTranslation('branchDeploys')
  const source = useGitSource(appName)
  const policy = usePreviewPolicy(appName)
  const shape = source.data
    ? imagePreviewShape(source.data, policy.data?.exclude_services)
    : null
  const stack = useComposeStack(shape?.kind === 'compose' ? appName : undefined)
  const [pr, setPr] = useState('')
  const [image, setImage] = useState('')
  const [images, setImages] = useState<Record<string, string>>({})
  const create = useCreateImagePreview(appName)

  const close = (
    <ModalFooter>
      <Button type="button" variant="outline" onClick={onClose}>
        {t('create.cancel')}
      </Button>
    </ModalFooter>
  )
  const notConnected =
    source.error instanceof ApiError && source.error.status === 404
  if (
    source.isPending ||
    policy.isPending ||
    (shape?.kind === 'compose' && stack.isPending)
  ) {
    return (
      <div className="grid gap-3" aria-busy="true">
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
        {close}
      </div>
    )
  }
  const blocked = notConnected
    ? t('create.imagesNeedSource')
    : source.data && !source.data.preview_enabled
      ? t('create.imagesNeedPreviews')
      : shape?.kind === 'static'
        ? t('create.imagesStatic')
        : null
  const failed = notConnected ? null : (source.error ?? stack.error)
  if (blocked || failed || !shape) {
    return (
      <div className="grid gap-4">
        {failed ? (
          <FormError error={failed} fallback={t('create.loadError')} />
        ) : (
          <p className="text-sm text-muted-foreground">{blocked}</p>
        )}
        {close}
      </div>
    )
  }

  const running = Object.fromEntries(
    (stack.data?.services ?? []).map((s) => [s.key, s.image]),
  )
  const keys =
    shape.kind === 'services' ? shape.required : Object.keys(running).sort()
  const sent = Object.fromEntries(
    keys
      .map((key) => [key, (images[key] ?? '').trim()] as const)
      .filter(([, ref]) => ref !== ''),
  )
  const prNumber = Number(pr)
  const prValid = Number.isInteger(prNumber) && prNumber > 0
  const imagesReady =
    shape.kind === 'single'
      ? image.trim() !== ''
      : shape.kind === 'services'
        ? keys.length > 0 && keys.every((key) => key in sent)
        : Object.keys(sent).length > 0

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (!prValid || !imagesReady || create.isPending) return
        create.mutate(
          {
            pr_number: prNumber,
            ...(shape.kind === 'single'
              ? { image: image.trim() }
              : { images: sent }),
          },
          {
            onSuccess: () => {
              toast.add({
                title: t('create.imagesDone', { number: prNumber }),
                type: 'success',
              })
              onClose()
            },
          },
        )
      }}
    >
      <Field>
        <FieldLabel htmlFor="new-preview-pr">{t('create.pr')}</FieldLabel>
        <Input
          id="new-preview-pr"
          className="max-w-32"
          inputMode="numeric"
          value={pr}
          disabled={create.isPending}
          aria-invalid={pr !== '' && !prValid}
          onChange={(e) => setPr(e.target.value.trim())}
        />
        <FieldHint>{t('create.prHint')}</FieldHint>
      </Field>
      {shape.kind === 'single' ? (
        <Field>
          <FieldLabel htmlFor="new-preview-image">
            {t('create.image')}
          </FieldLabel>
          <Input
            id="new-preview-image"
            className="font-mono"
            value={image}
            placeholder="ghcr.io/org/app:pr-42"
            disabled={create.isPending}
            onChange={(e) => setImage(e.target.value)}
          />
        </Field>
      ) : (
        <>
          <p className="text-sm text-muted-foreground">
            {shape.kind === 'compose'
              ? t('create.imagesCompose')
              : t('create.imagesServices')}
          </p>
          <ImageFields
            keys={keys}
            running={running}
            values={images}
            disabled={create.isPending}
            onChange={(key, value) =>
              setImages((prev) => ({ ...prev, [key]: value }))
            }
          />
        </>
      )}
      {create.isError ? (
        <FormError error={create.error} fallback={t('create.error')} />
      ) : null}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('create.cancel')}
        </Button>
        <Button
          type="submit"
          disabled={!prValid || !imagesReady || create.isPending}
        >
          {create.isPending ? t('create.stage.starting') : t('create.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

/** Starts a preview of the whole app from a folder on this computer or from images CI built. */
export default function NewPreviewDialog({
  appName,
  grouped,
  onClose,
}: {
  appName: string
  /** The app runs several services, so its own setup decides how a folder is built. */
  grouped: boolean
  onClose: () => void
}) {
  const { t } = useTranslation('branchDeploys')
  const [source, setSource] = useState<Source>('folder')
  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="md"
      title={t('create.title')}
      subtitle={t('create.subtitle', { app: appName })}
      keepOpenOnOutsidePress
      focusBody
    >
      <div className="grid gap-4">
        <SegmentedControl<Source>
          aria-label={t('create.source')}
          value={source}
          onValueChange={setSource}
          options={[
            {
              value: 'folder',
              label: t('create.sourceFolder'),
              icon: <FolderGlassIcon size="1.4em" />,
            },
            {
              value: 'images',
              label: t('create.sourceImages'),
              icon: <ImageGlassIcon size="1.4em" />,
            },
          ]}
        />
        {source === 'folder' ? (
          <FolderPreviewForm
            appName={appName}
            grouped={grouped}
            onClose={onClose}
          />
        ) : (
          <ImagePreviewForm appName={appName} onClose={onClose} />
        )}
      </div>
    </ModalShell>
  )
}

// ref: ca8b87685377
