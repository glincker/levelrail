import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { UploadStatus } from '../UploadStatus'
import { ApiError } from '../../lib/apiError'
import { useCreateApp } from '../../queries/apps'
import { useImageUpload } from '../../queries/imageUpload'
import { useReleaseNewAppGuard } from '../../hooks/useNewAppGuard'

const DEFAULT_PORT = 80

/** Upload a docker save archive, then create an app from one of its tags. */
export function ImageFileDrop() {
  const { t } = useTranslation('imageFile')
  const navigate = useNavigate()
  const releaseGuard = useReleaseNewAppGuard()
  const upload = useImageUpload()
  const create = useCreateApp()
  const [file, setFile] = useState<File | null>(null)
  const [name, setName] = useState('')
  const [port, setPort] = useState(String(DEFAULT_PORT))
  const [percent, setPercent] = useState(0)
  const sending = useRef<AbortController | null>(null)
  useEffect(() => () => sending.current?.abort(), [])
  const exists = upload.error instanceof ApiError && upload.error.status === 409
  const ref = upload.data?.refs[0]

  function send(overwrite: boolean) {
    if (!file) return
    sending.current?.abort()
    const ctrl = new AbortController()
    sending.current = ctrl
    setPercent(0)
    upload.mutate({
      file,
      overwrite,
      signal: ctrl.signal,
      onProgress: (fraction) => setPercent(Math.floor(fraction * 100)),
    })
  }

  function cancel() {
    sending.current?.abort()
    upload.reset()
  }

  function pick(next: File | null) {
    setFile(next)
    cancel()
  }

  return (
    <div className="space-y-3 text-sm">
      <p className="text-muted-foreground">{t('hint')}</p>
      <div
        onDragOver={(e) => {
          e.preventDefault()
        }}
        onDrop={(e) => {
          e.preventDefault()
          pick(e.dataTransfer.files[0] ?? null)
        }}
        className="rounded-lg border border-dashed border-border p-4"
      >
        <label className="block space-y-1">
          <span className="font-medium">{t('choose')}</span>
          <input
            type="file"
            accept=".tar,.tgz,.tar.gz"
            className="block w-full"
            onChange={(e) => {
              pick(e.target.files?.[0] ?? null)
            }}
          />
        </label>
        {file ? <p className="mt-1 break-all">{file.name}</p> : null}
      </div>
      {upload.isPending ? (
        <UploadStatus
          percent={percent}
          sending={t('progress', { percent })}
          processing={t('processing')}
        />
      ) : null}
      {upload.error ? <ApiErrorAlert error={upload.error} /> : null}
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          size="sm"
          disabled={!file || upload.isPending}
          onClick={() => {
            send(false)
          }}
        >
          {upload.isPending ? t('uploading') : t('upload')}
        </Button>
        {upload.isPending ? (
          <Button type="button" size="sm" variant="outline" onClick={cancel}>
            {t('cancel')}
          </Button>
        ) : null}
        {exists ? (
          <Button
            type="button"
            size="sm"
            variant="destructive"
            onClick={() => {
              send(true)
            }}
          >
            {t('replace')}
          </Button>
        ) : null}
      </div>
      {ref ? (
        <form
          className="space-y-2 border-t border-border pt-3"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate(
              { name, image: ref, port: Number(port) },
              {
                onSuccess: (app) => {
                  releaseGuard()
                  void navigate({
                    to: '/apps/$name',
                    params: { name: app.name },
                  })
                },
              },
            )
          }}
        >
          <p className="break-all">{t('loaded', { ref })}</p>
          <label className="block space-y-1">
            <span>{t('name')}</span>
            <Input
              required
              value={name}
              onChange={(e) => {
                setName(e.target.value)
              }}
            />
          </label>
          <label className="block space-y-1">
            <span>{t('port')}</span>
            <Input
              required
              type="number"
              min={1}
              max={65535}
              value={port}
              onChange={(e) => {
                setPort(e.target.value)
              }}
            />
          </label>
          {create.error ? <ApiErrorAlert error={create.error} /> : null}
          <Button type="submit" size="sm" disabled={create.isPending}>
            {t('create')}
          </Button>
        </form>
      ) : null}
    </div>
  )
}

// ref: 2f9e145cac97
