import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  LinkGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ImageUrlField } from '../ImageUrlField'
import { imageUploadErrorKey } from '../../lib/imageUploadError'
import {
  ORG_AVATAR_TYPES,
  ORG_BANNER_MAX_BYTES,
  useRemoveOrgBannerImage,
  useImportOrgBannerImage,
  useUploadOrgBannerImage,
} from '../../queries/organizationProfile'

export interface OrgBannerImageControlProps {
  orgId: string
  hasImage: boolean
  /** Local object URL while an upload is in flight, so the preview follows the pick. */
  onPreview: (url: string) => void
}

const MAX_KB = Math.round(ORG_BANNER_MAX_BYTES / 1024)

// Upload and remove for the banner image; the preset swatches stay beside it.
export function OrgBannerImageControl({
  orgId,
  hasImage,
  onPreview,
}: OrgBannerImageControlProps) {
  const { t } = useTranslation('settings')
  const inputRef = useRef<HTMLInputElement>(null)
  const upload = useUploadOrgBannerImage(orgId)
  const remove = useRemoveOrgBannerImage(orgId)
  const importUrl = useImportOrgBannerImage(orgId)
  const [urlOpen, setUrlOpen] = useState(false)
  const [urlUnsupported, setUrlUnsupported] = useState(false)
  const [error, setError] = useState('')
  const [progress, setProgress] = useState<number | null>(null)

  function send(file: File) {
    if (!(ORG_AVATAR_TYPES as readonly string[]).includes(file.type)) {
      setError(t('imageUpload.unsupportedType'))
      return
    }
    if (file.size > ORG_BANNER_MAX_BYTES) {
      setError(t('imageUpload.tooLarge'))
      return
    }
    setError('')
    setProgress(0)
    onPreview(URL.createObjectURL(file))
    upload.mutate(
      { file, onProgress: setProgress },
      {
        onError: (err) => {
          setError(t(imageUploadErrorKey(err)))
          onPreview('')
        },
        onSuccess: () => onPreview(''),
        onSettled: () => setProgress(null),
      },
    )
  }

  const busy = progress !== null || remove.isPending
  return (
    <div className="flex flex-wrap items-center gap-2">
      <input
        ref={inputRef}
        type="file"
        accept={ORG_AVATAR_TYPES.join(',')}
        className="sr-only"
        tabIndex={-1}
        aria-label={t('organizationHome.banner.input')}
        data-testid="org-banner-input"
        onChange={(e) => {
          const file = e.target.files?.[0]
          if (file) send(file)
          e.target.value = ''
        }}
      />
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={busy}
        title={t('organizationHome.banner.hint', { max: MAX_KB })}
        onClick={() => inputRef.current?.click()}
      >
        <UploadGlassIcon size="1.2em" aria-hidden="true" />
        {t('organizationHome.banner.upload')}
      </Button>
      {urlUnsupported ? null : (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={busy}
          onClick={() => setUrlOpen(true)}
        >
          <LinkGlassIcon size="1.2em" aria-hidden="true" />
          {t('imageUpload.fromUrl')}
        </Button>
      )}
      {hasImage ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={busy}
          onClick={() =>
            remove.mutate(undefined, {
              onError: (err) => setError(t(imageUploadErrorKey(err))),
            })
          }
        >
          <TrashGlassIcon size="1.2em" aria-hidden="true" />
          {t('organizationHome.banner.remove')}
        </Button>
      ) : null}
      {urlOpen ? (
        <div className="basis-full">
          <ImageUrlField
            onImport={(url) => importUrl.mutateAsync(url)}
            onClose={() => setUrlOpen(false)}
            onUnsupported={() => setUrlUnsupported(true)}
          />
        </div>
      ) : null}
      {progress !== null ? (
        <progress
          className="h-1.5 w-24 accent-foreground"
          max={1}
          value={progress}
          aria-label={t('organizationHome.banner.uploading')}
        />
      ) : null}
      {error ? (
        <p role="alert" className="text-xs text-tone-danger-fg">
          {error}
        </p>
      ) : null}
    </div>
  )
}
