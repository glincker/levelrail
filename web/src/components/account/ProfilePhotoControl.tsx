import { useRef, useState, type DragEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CameraGlassIcon,
  LinkGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { BrandIcon } from '../BrandIcon'
import { UserAvatar } from '../UserAvatar'
import { SELF_AVATAR_URL, forgetAvatarMiss } from '../../lib/avatarMisses'
import { imageUploadErrorKey } from '../../lib/imageUploadError'
import {
  ACCOUNT_AVATAR_MAX_BYTES,
  useRemoveMyAvatar,
  useSelfAvatarVersion,
  useUploadMyAvatar,
} from '../../queries/accountAvatar'
import {
  preferencesQueryOptions,
  useSavePreferences,
} from '../../queries/accountSelf'
import { ORG_AVATAR_TYPES } from '../../queries/organizationProfile'

const RING_RADIUS = 46

// The avatar is the control: menu on click, drop an image to upload, ring while sending.
export function ProfilePhotoControl({
  name,
  onError,
  onFromUrl,
}: {
  name: string
  onError: (message: string) => void
  /** Opens the inline URL field; omitted when the server has no import route. */
  onFromUrl?: () => void
}) {
  const { t } = useTranslation('settings')
  const inputRef = useRef<HTMLInputElement>(null)
  const version = useSelfAvatarVersion()
  const upload = useUploadMyAvatar()
  const remove = useRemoveMyAvatar()
  const save = useSavePreferences()
  const prefs = useQuery(preferencesQueryOptions()).data
  const [progress, setProgress] = useState<number | null>(null)
  const [dragging, setDragging] = useState(false)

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

  const busy = progress !== null || remove.isPending
  const gravatarOn = prefs?.gravatar ?? false
  return (
    <div
      className={cn(
        'group relative size-[88px] shrink-0 rounded-full',
        dragging && 'ring-ring',
      )}
      onDragOver={(e) => {
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={() => setDragging(false)}
      onDrop={onDrop}
    >
      <input
        ref={inputRef}
        type="file"
        accept={ORG_AVATAR_TYPES.join(',')}
        className="sr-only"
        tabIndex={-1}
        aria-label={t('accountPage.photo.input')}
        data-testid="profile-photo-input"
        onChange={(e) => {
          const file = e.target.files?.[0]
          if (file) send(file)
          e.target.value = ''
        }}
      />
      <DropdownMenu>
        <DropdownMenuTrigger
          disabled={busy}
          aria-label={t('accountPage.photo.change')}
          className="relative block size-full overflow-hidden rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          <UserAvatar
            src={SELF_AVATAR_URL}
            version={version}
            name={name}
            size="xl"
          />
          <span
            aria-hidden="true"
            className="absolute inset-0 flex items-center justify-center bg-black/45 text-white opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 motion-safe:transition-opacity"
          >
            <CameraGlassIcon className="size-7" />
          </span>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          side="bottom"
          align="start"
          sideOffset={8}
          className="w-52 p-1"
        >
          <DropdownMenuItem onClick={() => inputRef.current?.click()}>
            <UploadGlassIcon aria-hidden="true" />
            {t('accountPage.photo.upload')}
          </DropdownMenuItem>
          {onFromUrl ? (
            <DropdownMenuItem onClick={onFromUrl}>
              <LinkGlassIcon aria-hidden="true" />
              {t('imageUpload.fromUrl')}
            </DropdownMenuItem>
          ) : null}
          <DropdownMenuItem
            onClick={() => save.mutate({ gravatar: !gravatarOn })}
          >
            <BrandIcon name="gravatar" className="size-5" />
            {gravatarOn
              ? t('accountPage.photo.gravatarOff')
              : t('accountPage.photo.gravatarOn')}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={() =>
              remove.mutate(undefined, {
                onError: (err) => onError(t(imageUploadErrorKey(err))),
              })
            }
          >
            <TrashGlassIcon aria-hidden="true" />
            {t('accountPage.photo.remove')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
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
