import { useRef, useState, type DragEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CameraGlassIcon,
  LinkGlassIcon,
  SparklesGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { InfoTip } from '@/components/ui/info-tip'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { BrandIcon } from '../BrandIcon'
import { GeneratedAvatar } from '../GeneratedAvatar'
import { ImageUrlField } from '../ImageUrlField'
import { UserAvatar } from '../UserAvatar'
import { SELF_AVATAR_URL, forgetAvatarMiss } from '../../lib/avatarMisses'
import { AVATAR_STYLES, type AvatarStyle } from '../../lib/generatedAvatar'
import { imageUploadErrorKey } from '../../lib/imageUploadError'
import {
  ACCOUNT_AVATAR_MAX_BYTES,
  useImportMyAvatar,
  useRemoveMyAvatar,
  useSelfAvatarStyle,
  useSelfAvatarVersion,
  useSelfHasUploadedPhoto,
  useUploadMyAvatar,
} from '../../queries/accountAvatar'
import {
  preferencesQueryOptions,
  useSavePreferences,
} from '../../queries/accountSelf'
import { ORG_AVATAR_TYPES } from '../../queries/organizationProfile'
import {
  teamListQueryOptions,
  teamMembersQueryOptions,
} from '../../queries/teams'

const MAX_KB = Math.round(ACCOUNT_AVATAR_MAX_BYTES / 1024)

export interface AvatarPickerDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  name: string
  username: string
  urlSupported: boolean
  onUrlUnsupported: () => void
}

// Picks where the avatar comes from: uploaded photo, Gravatar, a URL, or generated art.
export function AvatarPickerDialog({
  open,
  onOpenChange,
  name,
  username,
  urlSupported,
  onUrlUnsupported,
}: AvatarPickerDialogProps) {
  const { t } = useTranslation('settings')
  const inputRef = useRef<HTMLInputElement>(null)
  const version = useSelfAvatarVersion()
  const upload = useUploadMyAvatar()
  const remove = useRemoveMyAvatar()
  const importUrl = useImportMyAvatar()
  const save = useSavePreferences()
  const prefs = useQuery(preferencesQueryOptions()).data
  const hasPhoto = useSelfHasUploadedPhoto(version) === true
  const [style, setStyle] = useSelfAvatarStyle(username)
  const [preview, setPreview] = useState('')
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState('')
  const [dragging, setDragging] = useState(false)
  const gravatarOn = prefs?.gravatar ?? false

  const teams = useQuery(teamListQueryOptions()).data
  const members = useQuery({
    ...teamMembersQueryOptions(teams?.[0]?.id ?? ''),
    enabled: Boolean(teams?.[0]),
  }).data
  const selfId = members?.find((m) => m.email === username)?.user_id

  const current = hasPhoto
    ? t('avatarPicker.showingPhoto')
    : gravatarOn
      ? t('avatarPicker.showingGravatar')
      : t('avatarPicker.showingGenerated')

  function send(file: File) {
    if (!(ORG_AVATAR_TYPES as readonly string[]).includes(file.type)) {
      setError(t('imageUpload.unsupportedType'))
      return
    }
    if (file.size > ACCOUNT_AVATAR_MAX_BYTES) {
      setError(t('imageUpload.tooLarge'))
      return
    }
    setError('')
    setProgress(0)
    setPreview(URL.createObjectURL(file))
    upload.mutate(
      { file, onProgress: setProgress },
      {
        onError: (err) => setError(t(imageUploadErrorKey(err))),
        onSuccess: () => forgetAvatarMiss(SELF_AVATAR_URL),
        onSettled: () => {
          setProgress(null)
          setPreview('')
        },
      },
    )
  }

  function onDrop(e: DragEvent<HTMLButtonElement>) {
    e.preventDefault()
    setDragging(false)
    const file = e.dataTransfer.files[0]
    if (file) send(file)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent size="confirm">
        <DialogHeader>
          <DialogTitle>{t('avatarPicker.title')}</DialogTitle>
          <DialogDescription>{current}</DialogDescription>
        </DialogHeader>
        <Tabs defaultValue="upload">
          <TabsList>
            <TabsTrigger
              value="upload"
              icon={<UploadGlassIcon aria-hidden="true" />}
            >
              {t('avatarPicker.upload')}
            </TabsTrigger>
            <TabsTrigger
              value="gravatar"
              icon={<BrandIcon name="gravatar" className="size-4" />}
            >
              {t('avatarPicker.gravatar')}
            </TabsTrigger>
            {urlSupported ? (
              <TabsTrigger
                value="url"
                icon={<LinkGlassIcon aria-hidden="true" />}
              >
                {t('imageUpload.fromUrl')}
              </TabsTrigger>
            ) : null}
            <TabsTrigger
              value="generated"
              icon={<SparklesGlassIcon aria-hidden="true" />}
            >
              {t('avatarPicker.generated')}
            </TabsTrigger>
          </TabsList>
          <TabsContent value="upload" className="pt-3">
            <input
              ref={inputRef}
              type="file"
              accept={ORG_AVATAR_TYPES.join(',')}
              className="sr-only"
              tabIndex={-1}
              aria-label={t('accountPage.photo.input')}
              data-testid="avatar-picker-input"
              onChange={(e) => {
                const file = e.target.files?.[0]
                if (file) send(file)
                e.target.value = ''
              }}
            />
            <button
              type="button"
              onClick={() => inputRef.current?.click()}
              onDragOver={(e) => {
                e.preventDefault()
                setDragging(true)
              }}
              onDragLeave={() => setDragging(false)}
              onDrop={onDrop}
              className={
                'flex w-full items-center gap-4 rounded-lg border border-dashed p-4 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring ' +
                (dragging ? 'border-ring bg-muted' : 'border-border')
              }
            >
              <span className="relative size-20 shrink-0 overflow-hidden rounded-full">
                {preview ? (
                  <img
                    src={preview}
                    alt=""
                    className="absolute inset-0 size-full object-cover"
                  />
                ) : (
                  <UserAvatar
                    src={SELF_AVATAR_URL}
                    version={version}
                    name={name}
                    avatarStyle={style ?? undefined}
                    size="xl"
                    className="size-20"
                  />
                )}
              </span>
              <span className="min-w-0 text-sm">
                <span className="block font-medium">
                  {t('avatarPicker.drop')}
                </span>
                <span className="block text-xs text-muted-foreground">
                  {t('accountPage.photo.hint', { max: MAX_KB })}
                </span>
              </span>
            </button>
            {progress !== null ? (
              <progress
                className="mt-2 h-1.5 w-full accent-foreground"
                max={1}
                value={progress}
                aria-label={t('accountPage.photo.uploading')}
              />
            ) : null}
          </TabsContent>
          <TabsContent value="gravatar" className="space-y-3 pt-3">
            <div className="flex items-center gap-4">
              {selfId && gravatarOn ? (
                <UserAvatar userId={selfId} name={name} size="xl" />
              ) : (
                <span className="flex size-[88px] items-center justify-center rounded-full bg-muted">
                  <BrandIcon name="gravatar" className="size-9" />
                </span>
              )}
              <div className="min-w-0 space-y-1.5 text-sm">
                <label className="flex items-center gap-2 font-medium">
                  <Switch
                    checked={gravatarOn}
                    onCheckedChange={(on) => save.mutate({ gravatar: on })}
                  />
                  {t('avatarPicker.useGravatar')}
                  <InfoTip label={t('avatarPicker.gravatarTip')}>
                    {t('avatarPicker.gravatarNote')}
                  </InfoTip>
                </label>
                <p className="text-xs text-muted-foreground">
                  {t('avatarPicker.gravatarNote')}
                </p>
              </div>
            </div>
          </TabsContent>
          {urlSupported ? (
            <TabsContent value="url" className="pt-3">
              <ImageUrlField
                onImport={(url) => importUrl.mutateAsync(url)}
                onClose={() => onOpenChange(false)}
                onUnsupported={onUrlUnsupported}
              />
            </TabsContent>
          ) : null}
          <TabsContent value="generated" className="pt-3">
            <ul
              role="radiogroup"
              aria-label={t('avatarPicker.generated')}
              className="grid grid-cols-6 gap-2"
            >
              {AVATAR_STYLES.map((s: AvatarStyle) => (
                <li key={s}>
                  <button
                    type="button"
                    role="radio"
                    aria-checked={style === s}
                    aria-label={t(`avatarPicker.styles.${s}`)}
                    title={t(`avatarPicker.styles.${s}`)}
                    onClick={() => setStyle(s)}
                    className={
                      'relative block aspect-square w-full overflow-hidden rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring ' +
                      (style === s
                        ? 'ring-2 ring-foreground'
                        : 'ring-1 ring-foreground/15')
                    }
                  >
                    <GeneratedAvatar id={username} name={name} style={s} />
                  </button>
                </li>
              ))}
            </ul>
          </TabsContent>
        </Tabs>
        {error ? (
          <p role="alert" className="text-xs text-tone-danger-fg">
            {error}
          </p>
        ) : null}
        <DialogFooter>
          {hasPhoto ? (
            <Button
              type="button"
              variant="ghost"
              disabled={remove.isPending}
              onClick={() =>
                remove.mutate(undefined, {
                  onError: (err) => setError(t(imageUploadErrorKey(err))),
                })
              }
            >
              <TrashGlassIcon size="1.2em" aria-hidden="true" />
              {t('accountPage.photo.remove')}
            </Button>
          ) : null}
          <Button type="button" onClick={() => onOpenChange(false)}>
            <CameraGlassIcon size="1.2em" aria-hidden="true" />
            {t('avatarPicker.done')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
