import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { formatSize } from '../lib/format'
import type { RunTarget } from '../lib/pipelineScope'
import {
  artifactDownloadUrl,
  useArtifactFiles,
  useArtifactPreview,
  type ArtifactPreview,
} from '../queries/pipelineExtras'

// Job output is untrusted: only these types may reach an <img>, everything else is text.
const IMAGE_TYPES = new Set([
  'image/png',
  'image/jpeg',
  'image/gif',
  'image/webp',
])

export default function PipelineArtifactViewer({
  app,
  runId,
  artifactId,
  job,
  onClose,
}: Readonly<{
  app: RunTarget
  runId: string
  artifactId: string
  job: string
  onClose: () => void
}>) {
  const { t } = useTranslation('pipelines')
  const files = useArtifactFiles(app, runId, artifactId)
  const [picked, setPicked] = useState('')
  const list = files.data?.files ?? []
  const path = picked || (list[0]?.path ?? '')
  const preview = useArtifactPreview(app, runId, artifactId, path)

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="xl"
      title={t('artifacts.viewerTitle', { job })}
      subtitle={t('artifacts.viewerNote')}
    >
      {files.isLoading ? (
        <Skeleton className="h-64 w-full" />
      ) : files.error ? (
        <p role="alert" className="text-sm text-destructive">
          {files.error.message}
        </p>
      ) : list.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('artifacts.noFiles')}
        </p>
      ) : (
        <div className="grid gap-4 md:grid-cols-[16rem_minmax(0,1fr)]">
          <div className="max-h-48 overflow-y-auto md:max-h-[60dvh]">
            <ul aria-label={t('artifacts.files')} className="space-y-0.5">
              {list.map((f) => (
                <li key={f.path}>
                  <button
                    type="button"
                    aria-current={f.path === path ? 'true' : undefined}
                    onClick={() => {
                      setPicked(f.path)
                    }}
                    className={cn(
                      'w-full rounded-md px-2 py-1.5 text-left text-xs outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring',
                      f.path === path && 'bg-muted font-medium',
                    )}
                  >
                    <span className="block font-mono break-all">{f.path}</span>
                    <span className="tabular-nums text-muted-foreground">
                      {formatSize(f.size_bytes)}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
            {files.data?.truncated ? (
              <p className="p-2 text-xs text-muted-foreground">
                {t('artifacts.moreFiles', { count: list.length })}
              </p>
            ) : null}
          </div>
          <div className="min-w-0">
            {preview.isLoading ? (
              <Skeleton className="h-64 w-full" />
            ) : preview.error ? (
              <p role="alert" className="text-sm text-muted-foreground">
                {preview.error.message}
              </p>
            ) : preview.data ? (
              <PreviewBody preview={preview.data} />
            ) : null}
          </div>
        </div>
      )}
      <ModalFooter
        status={preview.data?.truncated ? t('artifacts.truncated') : undefined}
      >
        <Button type="button" variant="outline" onClick={onClose}>
          {t('artifacts.close')}
        </Button>
        <a
          href={artifactDownloadUrl(app, runId, artifactId)}
          download
          className={buttonVariants({})}
        >
          <DownloadGlassIcon size="1.4em" aria-hidden="true" />
          {t('artifacts.download')}
        </a>
      </ModalFooter>
    </ModalShell>
  )
}

function PreviewBody({ preview }: Readonly<{ preview: ArtifactPreview }>) {
  if (preview.kind === 'image') {
    if (!IMAGE_TYPES.has(preview.content_type)) return null
    return (
      <img
        src={`data:${preview.content_type};base64,${preview.data ?? ''}`}
        alt={preview.path}
        className="mx-auto max-h-[60dvh] max-w-full object-contain"
      />
    )
  }
  return (
    <pre
      tabIndex={0}
      aria-label={preview.path}
      className="max-h-[60dvh] overflow-auto rounded-lg border bg-muted/40 p-3 font-mono text-xs"
    >
      {preview.text ?? ''}
    </pre>
  )
}

// ref: c1eb037ef3a6
