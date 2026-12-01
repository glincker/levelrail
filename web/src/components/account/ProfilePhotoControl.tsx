import { useState, type DragEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { CameraGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { AvatarPickerDialog } from './AvatarPickerDialog'
import { UserAvatar } from '../UserAvatar'
import { SELF_AVATAR_URL, forgetAvatarMiss } from '../../lib/avatarMisses'
import { imageUploadErrorKey } from '../../lib/imageUploadError'
import {
  ACCOUNT_AVATAR_MAX_BYTES,
  useSelfAvatarStyle,
  useSelfAvatarVersion,
  useUploadMyAvatar,
} from '../../queries/accountAvatar'
import { ORG_AVATAR_TYPES } from '../../queries/organizationProfile'

const RING_RADIUS = 46

// The avatar is the control: menu on click, drop an image to upload, ring while sending.
export function ProfilePhotoControl({
  name,
  username,
  onError,
}: {
  name: string
  username: string
  onError: (message: string) => void
}) {
  const { t } = useTranslation('settings')
  const version = useSelfAvatarVersion()
  const upload = useUploadMyAvatar()
  const [style] = useSelfAvatarStyle(username)
  const [progress, setProgress] = useState<number | null>(null)
  const [dragging, setDragging] = useState(false)
  const [pickerOpen, setPickerOpen] = useState(false)
  const [urlUnsupported, setUrlUnsupported] = useState(false)

  function send(file: File) {
    if (!(ORG_AVATAR_TYPES as readonly string[]).includes(file.type)) {
      onError(t('imageUpload.unsupportedType'))
      return
    }
    if (file.size > ACCOUNT_AVATAR_MAX_BYTES) {
      onError(t('imageUpload.tooLarge'))
      return
    }
    onError('')
    setProgress(0)
    upload.mutate(
      { file, onProgress: setProgress },
      {
        onError: (err) => onError(t(imageUploadErrorKey(err))),
        onSuccess: () => forgetAvatarMiss(SELF_AVATAR_URL),
        onSettled: () => setProgress(null),
      },
    )
  }

  function onDrop(e: DragEvent<HTMLDivElement>) {
    e.preventDefault()
    setDragging(false)
    const file = e.dataTransfer.files[0]
    if (file) send(file)
  }

  return (
    <div
      className={cn(
        'group relative size-[88px] shrink-0 rounded-full',
        dragging && 'ring-2 ring-ring',
      )}
      onDragOver={(e) => {
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={() => setDragging(false)}
      onDrop={onDrop}
    >
      <button
        type="button"
        disabled={progress !== null}
        aria-label={t('accountPage.photo.change')}
        onClick={() => setPickerOpen(true)}
        className="relative block size-full overflow-hidden rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        <UserAvatar
          src={SELF_AVATAR_URL}
          version={version}
          name={name}
          avatarStyle={style ?? undefined}
          size="xl"
        />
        <span
          aria-hidden="true"
          className="absolute inset-0 flex items-center justify-center bg-black/45 text-white opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 motion-safe:transition-opacity"
        >
          <CameraGlassIcon className="size-7" />
        </span>
      </button>
      <AvatarPickerDialog
        open={pickerOpen}
        onOpenChange={setPickerOpen}
        name={name}
        username={username}
        urlSupported={!urlUnsupported}
        onUrlUnsupported={() => setUrlUnsupported(true)}
      />
      {progress !== null ? (
        <svg
          viewBox="0 0 100 100"
          role="progressbar"
          aria-label={t('accountPage.photo.uploading')}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={Math.round(progress * 100)}
          className="pointer-events-none absolute inset-0 size-full -rotate-90"
        >
          <circle
            cx="50"
            cy="50"
            r={RING_RADIUS}
            pathLength={100}
            strokeDasharray={`${Math.round(progress * 100)} 100`}
            className="fill-none stroke-ring stroke-[4]"
          />
        </svg>
      ) : null}
    </div>
  )
}
