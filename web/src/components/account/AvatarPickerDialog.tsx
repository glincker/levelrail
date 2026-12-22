import { useEffect, useMemo, useRef, useState, type DragEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ImageGlassIcon,
  LinkGlassIcon,
  SparklesGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { InfoTip } from '@/components/ui/info-tip'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { BrandIcon } from '../BrandIcon'
import { GeneratedAvatar } from '../GeneratedAvatar'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { UserAvatar } from '../UserAvatar'
import { SELF_AVATAR_URL, forgetAvatarMiss } from '../../lib/avatarMisses'
import { cn } from '@/lib/utils'
import { ApiError } from '../../lib/apiError'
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
import { TruncatedText } from '@/components/ui/TruncatedText'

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
  const [picked, setPicked] = useState<File | null>(null)
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState('')
  const [dragging, setDragging] = useState(false)
  const [url, setUrl] = useState('')
  const [fetching, setFetching] = useState(false)
  const gravatarOn = prefs?.gravatar ?? false

  const preview = useMemo(
    () => (picked ? URL.createObjectURL(picked) : ''),
    [picked],
  )
  // Revoked so a long session does not hold the picked image.
  useEffect(() => {
    return () => {
      if (preview) URL.revokeObjectURL(preview)
    }
  }, [preview])

  const teams = useQuery(teamListQueryOptions()).data
  const members = useQuery({
    ...teamMembersQueryOptions(teams?.[0]?.id ?? ''),
    enabled: Boolean(teams?.[0]),
  }).data
  const selfId = members?.find((m) => m.email === username)?.user_id

  const source = hasPhoto ? 'photo' : gravatarOn ? 'gravatar' : 'generated'
  const currentLabel = {
    photo: t('avatarPicker.showingPhoto'),
    gravatar: t('avatarPicker.showingGravatar'),
    generated: t('avatarPicker.showingGenerated'),
  }[source]

  function pick(file: File) {
    if (!(ORG_AVATAR_TYPES as readonly string[]).includes(file.type)) {
      setError(t('imageUpload.unsupportedType'))
      return
    }
    if (file.size > ACCOUNT_AVATAR_MAX_BYTES) {
      setError(t('imageUpload.tooLarge'))
      return
    }
    setError('')
    setPicked(file)
  }

  function sendPicked() {
    if (!picked) return
    setProgress(0)
    upload.mutate(
      { file: picked, onProgress: setProgress },
      {
        onError: (err) => setError(t(imageUploadErrorKey(err))),
        onSuccess: () => {
          forgetAvatarMiss(SELF_AVATAR_URL)
          setPicked(null)
        },
        onSettled: () => setProgress(null),
      },
    )
  }

  function onDrop(e: DragEvent<HTMLButtonElement>) {
    e.preventDefault()
    setDragging(false)
    const file = e.dataTransfer.files[0]
    if (file) pick(file)
  }

  async function fetchUrl() {
    if (url.trim() === '') return
    setFetching(true)
    setError('')
    try {
      await importUrl.mutateAsync(url.trim())
      forgetAvatarMiss(SELF_AVATAR_URL)
      setUrl('')
    } catch (err) {
      if (err instanceof ApiError && err.status === 404 && !err.code) {
        onUrlUnsupported()
      } else {
        setError(t(imageUploadErrorKey(err)))
      }
    } finally {
      setFetching(false)
    }
  }

  async function paste() {
    try {
      setUrl((await navigator.clipboard.readText()).trim())
    } catch {
      // Clipboard access can be denied; typing still works.
    }
  }

  const sourceIcon =
    source === 'gravatar' ? (
      <BrandIcon name="gravatar" className="size-4" />
    ) : source === 'photo' ? (
      <ImageGlassIcon aria-hidden="true" />
    ) : (
      <SparklesGlassIcon aria-hidden="true" />
    )
  const bodyCls = 'min-h-60'
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent size="confirm" className="sm:max-w-[32.5rem]">
        <DialogHeader className="flex-row items-center gap-4 text-left">
          <UserAvatar
            src={SELF_AVATAR_URL}
            version={version}
            name={name}
            avatarStyle={style ?? undefined}
            size="xl"
            className="size-[72px]"
          />
          <div className="min-w-0 space-y-1.5">
            <DialogTitle>{t('avatarPicker.title')}</DialogTitle>
            <Badge variant="muted" data-testid="avatar-source">
              {sourceIcon}
              {currentLabel}
            </Badge>
          </div>
        </DialogHeader>
        <Tabs defaultValue="upload">
          <TabsList className="grid w-full grid-cols-4">
            <TabsTrigger
              value="upload"
              aria-label={t('accountPage.photo.upload')}
              icon={<UploadGlassIcon aria-hidden="true" />}
            >
              <TruncatedText
                as="span"
                text={t('avatarPicker.upload')}
                className="truncate"
              />
            </TabsTrigger>
            <TabsTrigger
              value="gravatar"
              aria-label={t('avatarPicker.gravatar')}
              icon={<BrandIcon name="gravatar" className="size-4" />}
            >
              <TruncatedText
                as="span"
                text={t('avatarPicker.gravatar')}
                className="truncate"
              />
            </TabsTrigger>
            {urlSupported ? (
              <TabsTrigger
                value="url"
                aria-label={t('imageUpload.fromUrl')}
                icon={<LinkGlassIcon aria-hidden="true" />}
              >
                <TruncatedText
                  as="span"
                  text={t('avatarPicker.url')}
                  className="truncate"
                />
              </TabsTrigger>
            ) : null}
            <TabsTrigger
              value="generated"
              aria-label={t('avatarPicker.generated')}
              icon={<SparklesGlassIcon aria-hidden="true" />}
            >
              <TruncatedText
                as="span"
                text={t('avatarPicker.style')}
                className="truncate"
              />
            </TabsTrigger>
          </TabsList>
          <TabsContent value="upload" className={cn(bodyCls, 'pt-3')}>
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
                if (file) pick(file)
                e.target.value = ''
              }}
            />
            {picked ? (
              <div className="flex h-full min-h-60 flex-col items-center justify-center gap-3">
                <span className="relative size-32 overflow-hidden rounded-full ring-1 ring-foreground/15">
                  <img
                    src={preview}
                    alt={t('avatarPicker.cropPreview')}
                    className="absolute inset-0 size-full object-cover"
                  />
                </span>
                {progress !== null ? (
                  <progress
                    className="h-1.5 w-40 accent-foreground"
                    max={1}
                    value={progress}
                    aria-label={t('accountPage.photo.uploading')}
                  />
                ) : null}
                <div className="flex gap-2">
                  <Button
                    type="button"
                    size="sm"
                    disabled={progress !== null}
                    onClick={sendPicked}
                  >
                    {t('avatarPicker.save')}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={progress !== null}
                    onClick={() => setPicked(null)}
                  >
                    {t('imageUpload.cancel')}
                  </Button>
                </div>
              </div>
            ) : (
              <button
                type="button"
                onClick={() => inputRef.current?.click()}
                onDragOver={(e) => {
                  e.preventDefault()
                  setDragging(true)
                }}
                onDragLeave={() => setDragging(false)}
                onDrop={onDrop}
                className={cn(
                  'flex min-h-60 w-full flex-col items-center justify-center gap-3 rounded-lg border border-dashed outline-none focus-visible:ring-2 focus-visible:ring-ring',
                  dragging ? 'border-ring bg-muted' : 'border-border',
                )}
              >
                <UploadGlassIcon
                  aria-hidden="true"
                  className="size-10 text-muted-foreground"
                />
                <span className="text-sm font-medium">
                  {t('avatarPicker.drop')}
                </span>
                <Badge variant="muted">
                  {t('accountPage.photo.hint', { max: MAX_KB })}
                </Badge>
              </button>
            )}
          </TabsContent>
          <TabsContent value="gravatar" className={cn(bodyCls, 'pt-3')}>
            <div className="flex min-h-60 flex-col items-center justify-center gap-3 text-center">
              {selfId && gravatarOn ? (
                <UserAvatar
                  userId={selfId}
                  name={name}
                  size="xl"
                  className="size-32 text-5xl"
                />
              ) : (
                <span className="flex size-32 items-center justify-center rounded-full bg-muted">
                  <BrandIcon name="gravatar" className="size-14" />
                </span>
              )}
              <p className="flex items-center gap-1 text-sm text-muted-foreground">
                {t('avatarPicker.gravatarShort')}
                <InfoTip label={t('avatarPicker.gravatarTip')}>
                  {t('avatarPicker.gravatarNote')}
                </InfoTip>
              </p>
              <Button
                type="button"
                disabled={save.isPending}
                variant={gravatarOn ? 'outline' : 'default'}
                onClick={() => save.mutate({ gravatar: !gravatarOn })}
              >
                {gravatarOn
                  ? t('avatarPicker.gravatarStop')
                  : t('avatarPicker.useGravatar')}
              </Button>
            </div>
          </TabsContent>
          {urlSupported ? (
            <TabsContent value="url" className={cn(bodyCls, 'pt-3')}>
              <form
                className="flex min-h-60 flex-col justify-center gap-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void fetchUrl()
                }}
              >
                <label htmlFor="avatar-url" className="text-sm font-medium">
                  {t('imageUpload.urlLabel')}
                </label>
                <div className="flex gap-2">
                  <Input
                    id="avatar-url"
                    type="url"
                    value={url}
                    placeholder={t('imageUpload.urlPlaceholder')}
                    onChange={(e) => setUrl(e.target.value)}
                  />
                  <Button
                    type="button"
                    variant="outline"
                    onClick={() => void paste()}
                  >
                    {t('avatarPicker.paste')}
                  </Button>
                  <Button
                    type="submit"
                    disabled={fetching || url.trim() === ''}
                  >
                    {t('avatarPicker.fetch')}
                  </Button>
                </div>
              </form>
            </TabsContent>
          ) : null}
          <TabsContent value="generated" className={cn(bodyCls, 'pt-3')}>
            <ul
              role="radiogroup"
              aria-label={t('avatarPicker.generated')}
              className="grid min-h-60 grid-cols-3 content-center gap-3"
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
                    className={cn(
                      'relative mx-auto block aspect-square w-20 overflow-hidden rounded-full outline-none focus-visible:ring-2 focus-visible:ring-ring',
                      style === s
                        ? 'ring-2 ring-state-accent ring-offset-2 ring-offset-popover'
                        : 'ring-1 ring-foreground/15',
                    )}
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
        <div className="flex items-center justify-between gap-2">
          {hasPhoto ? (
            <Button
              type="button"
              variant="ghost"
              className="text-tone-danger-fg"
              disabled={remove.isPending}
              onClick={() =>
                remove.mutate(undefined, {
                  onError: (err) => setError(t(imageUploadErrorKey(err))),
                })
              }
            >
              {t('accountPage.photo.remove')}
            </Button>
          ) : (
            <span />
          )}
          <Button type="button" onClick={() => onOpenChange(false)}>
            {t('avatarPicker.done')}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
