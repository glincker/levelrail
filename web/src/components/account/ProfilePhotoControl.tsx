import { Suspense, lazy, useState, type DragEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { CameraGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { UserAvatar } from '../UserAvatar'
import { SELF_AVATAR_URL } from '../../lib/avatarMisses'
import {
  useSelfAvatarStyle,
  useSelfAvatarVersion,
} from '../../queries/accountAvatar'

const loadPicker = () => import('./AvatarPickerDialog')
const AvatarPickerDialog = lazy(() =>
  loadPicker().then((m) => ({ default: m.AvatarPickerDialog })),
)

// The avatar is the control: click to open the picker, or drop an image to open it on the crop.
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
  const [style] = useSelfAvatarStyle(username)
  const [dragging, setDragging] = useState(false)
  const [open, setOpen] = useState(false)
  // Counts openings: each one starts a fresh dialog, and none loads its code before the first.
  const [session, setSession] = useState(0)
  const [dropped, setDropped] = useState<File | null>(null)
  const [urlUnsupported, setUrlUnsupported] = useState(false)

  function show(file: File | null) {
    onError('')
    setDropped(file)
    setSession((n) => n + 1)
    setOpen(true)
  }

  function onDrop(e: DragEvent<HTMLDivElement>) {
    e.preventDefault()
    setDragging(false)
    const file = e.dataTransfer.files[0]
    if (file) show(file)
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
        aria-label={t('accountPage.photo.change')}
        onPointerEnter={() => void loadPicker()}
        onFocus={() => void loadPicker()}
        onClick={() => show(null)}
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
      {session > 0 ? (
        <Suspense fallback={null}>
          <AvatarPickerDialog
            key={session}
            open={open}
            onOpenChange={setOpen}
            name={name}
            username={username}
            initialFile={dropped}
            urlSupported={!urlUnsupported}
            onUrlUnsupported={() => setUrlUnsupported(true)}
          />
        </Suspense>
      ) : null}
    </div>
  )
}
