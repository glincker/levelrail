import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type ClipboardEvent,
  type DragEvent,
} from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ImageGlassIcon,
  LinkGlassIcon,
  SparklesGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { InfoTip } from '@/components/ui/info-tip'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { BrandIcon } from '../BrandIcon'
import { GeneratedAvatar } from '../GeneratedAvatar'
import { UserAvatar } from '../UserAvatar'
import { AvatarCropper } from './AvatarCropper'
import { AvatarDesigner } from './AvatarDesigner'
import { AvatarStage } from './AvatarStage'
import { ApiError } from '../../lib/apiError'
import {
  AVATAR_FILE_TYPES,
  AVATAR_SOURCE_MAX_BYTES,
  AVATAR_ZOOM_MAX,
  CENTERED,
  canvasToAvatar,
  clampView,
  loadAvatarSource,
  svgToAvatar,
  type CropView,
} from '../../lib/avatarImage'
import { SELF_AVATAR_URL, forgetAvatarMiss } from '../../lib/avatarMisses'
import {
  defaultAvatarRecipe,
  readAvatarRecipe,
  writeAvatarRecipe,
} from '../../lib/generatedAvatar'
import { imageUploadErrorKey } from '../../lib/imageUploadError'
import {
  ACCOUNT_AVATAR_MAX_BYTES,
  useImportMyAvatar,
  useRemoveMyAvatar,
  useSelfAvatarStyle,
  useSelfAvatarVersion,
  useUploadMyAvatar,
} from '../../queries/accountAvatar'
import {
  preferencesQueryOptions,
  useSavePreferences,
} from '../../queries/accountSelf'
import { sessionQueryOptions } from '../../queries/security'
import {
  teamListQueryOptions,
  teamMembersQueryOptions,
} from '../../queries/teams'

const MAX_MB = Math.round(AVATAR_SOURCE_MAX_BYTES / 1048576)
const PANEL = 'min-h-56 pt-4'

type Tab = 'upload' | 'gravatar' | 'url' | 'generated'

export interface AvatarPickerDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  name: string
  username: string
  /** An image dropped on the avatar, opened straight on the crop. */
  initialFile?: File | null
  urlSupported: boolean
  onUrlUnsupported: () => void
}

// Picks where the avatar comes from: a cropped photo, Gravatar, a URL, or generated art.
export function AvatarPickerDialog({
  open,
  onOpenChange,
  name,
  username,
  initialFile = null,
  urlSupported,
  onUrlUnsupported,
}: AvatarPickerDialogProps) {
  const { t } = useTranslation('settings')
  const inputRef = useRef<HTMLInputElement>(null)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const artRef = useRef<SVGSVGElement>(null)
  const version = useSelfAvatarVersion()
  const upload = useUploadMyAvatar()
  const remove = useRemoveMyAvatar()
  const importUrl = useImportMyAvatar()
  const savePrefs = useSavePreferences()
  const gravatarOn = useQuery(preferencesQueryOptions()).data?.gravatar ?? false
  // Gravatar hashes the email with crypto.subtle, which plain HTTP lacks.
  const insecure = window.isSecureContext === false
  const hasPhoto = useQuery(sessionQueryOptions()).data?.has_avatar === true
  const [legacyStyle] = useSelfAvatarStyle(username)
  const [tab, setTab] = useState<Tab>('upload')
  const [image, setImage] = useState<ImageBitmap | null>(null)
  const [isJpeg, setIsJpeg] = useState(false)
  const [view, setView] = useState<CropView>(CENTERED)
  const [recipe, setRecipe] = useState(
    () => readAvatarRecipe(username) ?? defaultAvatarRecipe(username),
  )
  const [dragging, setDragging] = useState(false)
  const [url, setUrl] = useState('')
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [imported, setImported] = useState(false)

  const teams = useQuery(teamListQueryOptions()).data
  const members = useQuery({
    ...teamMembersQueryOptions(teams?.[0]?.id ?? ''),
    enabled: Boolean(teams?.[0]) && gravatarOn,
  }).data
  const selfId = members?.find((m) => m.email === username)?.user_id

  // Bitmaps hold decoded pixels outside the JS heap, so free each one when it is replaced.
  useEffect(() => () => image?.close(), [image])

  const pick = useCallback(
    async (file: File) => {
      setTab('upload')
      if (!(AVATAR_FILE_TYPES as readonly string[]).includes(file.type)) {
        setError(t('avatarPicker.unsupported'))
        return
      }
      if (file.size > AVATAR_SOURCE_MAX_BYTES) {
        setError(t('imageUpload.tooLarge'))
        return
      }
      try {
        const next = await loadAvatarSource(file)
        setError('')
        setView(CENTERED)
        setIsJpeg(file.type === 'image/jpeg')
        setImage(next)
      } catch {
        setError(t('imageUpload.invalid'))
      }
    },
    [t],
  )

  const opened = useRef(false)
  useEffect(() => {
    if (!initialFile || opened.current) return
    opened.current = true
    void pick(initialFile)
  }, [initialFile, pick])

  const cropping = tab === 'upload' && image !== null
  const designing = tab === 'generated'

  async function saveDraft() {
    if (saving) return
    setSaving(true)
    setError('')
    try {
      let file: Blob | null = null
      if (designing && artRef.current) {
        file = await svgToAvatar(artRef.current, ACCOUNT_AVATAR_MAX_BYTES)
      } else if (cropping && canvasRef.current) {
        file = await canvasToAvatar(
          canvasRef.current,
          ACCOUNT_AVATAR_MAX_BYTES,
          isJpeg,
        )
      }
      if (!file) return
      await upload.mutateAsync({ file })
      if (designing) writeAvatarRecipe(username, recipe)
      forgetAvatarMiss(SELF_AVATAR_URL)
      onOpenChange(false)
    } catch (err) {
      setError(t(imageUploadErrorKey(err)))
    } finally {
      setSaving(false)
    }
  }

  async function fetchUrl() {
    if (url.trim() === '' || importUrl.isPending) return
    setError('')
    setImported(false)
    try {
      await importUrl.mutateAsync(url.trim())
      forgetAvatarMiss(SELF_AVATAR_URL)
      setUrl('')
      setImported(true)
    } catch (err) {
      if (err instanceof ApiError && err.status === 404 && !err.code) {
        setTab('upload')
        onUrlUnsupported()
      } else if (
        err instanceof ApiError &&
        err.code === 'image_unsupported_type'
      ) {
        setError(t('avatarPicker.urlUnsupported'))
      } else {
        setError(t(imageUploadErrorKey(err)))
      }
    }
  }

  async function paste() {
    try {
      setUrl((await navigator.clipboard.readText()).trim())
    } catch {
      // Clipboard access can be denied; typing still works.
    }
  }

  function onDrop(e: DragEvent) {
    e.preventDefault()
    setDragging(false)
    const file = e.dataTransfer.files[0]
    if (file) void pick(file)
  }

  function onPaste(e: ClipboardEvent) {
    const file = e.clipboardData.files[0]
    if (!file) return
    e.preventDefault()
    void pick(file)
  }

  const source = hasPhoto ? 'photo' : gravatarOn ? 'gravatar' : 'generated'
  const currentLabel = {
    photo: t('avatarPicker.showingPhoto'),
    gravatar: t('avatarPicker.showingGravatar'),
    generated: t('avatarPicker.showingGenerated'),
  }[source]
  const sourceIcon = {
    photo: <ImageGlassIcon aria-hidden="true" />,
    gravatar: <BrandIcon name="gravatar" className="size-4" />,
    generated: <SparklesGlassIcon aria-hidden="true" />,
  }[source]

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="md"
      expandable={false}
      focusBody
      title={t('avatarPicker.title')}
    >
      <div
        data-testid="avatar-dropzone"
        className={cn(
          'grid gap-4 rounded-2xl sm:grid-cols-[13rem_minmax(0,1fr)] sm:gap-5',
          dragging && 'ring-2 ring-ring ring-offset-4 ring-offset-popover',
        )}
        onDragOver={(e) => {
          e.preventDefault()
          setDragging(true)
        }}
        onDragLeave={(e) => {
          if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
            setDragging(false)
          }
        }}
        onDrop={onDrop}
        onPaste={onPaste}
      >
        <AvatarStage
          palette={designing ? recipe.palette : 'ocean'}
          footer={
            <>
              <p className="max-w-full text-sm font-medium break-words">
                {name}
              </p>
              <Badge variant="muted" data-testid="avatar-source">
                {cropping || designing ? null : sourceIcon}
                {cropping || designing
                  ? t('avatarPicker.preview')
                  : currentLabel}
              </Badge>
            </>
          }
        >
          {cropping ? (
            <AvatarCropper
              image={image}
              view={view}
              onViewChange={setView}
              canvasRef={canvasRef}
              label={t('avatarPicker.move')}
            />
          ) : designing ? (
            <GeneratedAvatar
              id={recipe.seed}
              name={name}
              variant={recipe.style}
              palette={recipe.palette}
              svgRef={artRef}
            />
          ) : (
            <UserAvatar
              src={SELF_AVATAR_URL}
              version={version}
              name={name}
              avatarStyle={legacyStyle ?? undefined}
              size="xl"
              className="size-full text-5xl"
            />
          )}
        </AvatarStage>
        <div className="min-w-0">
          <Tabs
            value={tab}
            onValueChange={(v) => {
              setTab(v as Tab)
              setError('')
            }}
          >
            <TabsList
              className={cn(
                'grid w-full',
                urlSupported ? 'grid-cols-4' : 'grid-cols-3',
              )}
            >
              <TabsTrigger
                value="upload"
                aria-label={t('accountPage.photo.upload')}
                icon={
                  <UploadGlassIcon
                    aria-hidden="true"
                    className="max-sm:hidden"
                  />
                }
              >
                <TruncatedText
                  as="span"
                  text={t('avatarPicker.upload')}
                  className="truncate"
                />
              </TabsTrigger>
              <TabsTrigger
                value="generated"
                aria-label={t('avatarPicker.generated')}
                icon={
                  <SparklesGlassIcon
                    aria-hidden="true"
                    className="max-sm:hidden"
                  />
                }
              >
                <TruncatedText
                  as="span"
                  text={t('avatarPicker.style')}
                  className="truncate"
                />
              </TabsTrigger>
              {urlSupported ? (
                <TabsTrigger
                  value="url"
                  aria-label={t('imageUpload.fromUrl')}
                  icon={
                    <LinkGlassIcon
                      aria-hidden="true"
                      className="max-sm:hidden"
                    />
                  }
                >
                  <TruncatedText
                    as="span"
                    text={t('avatarPicker.url')}
                    className="truncate"
                  />
                </TabsTrigger>
              ) : null}
              <TabsTrigger
                value="gravatar"
                aria-label={t('avatarPicker.gravatar')}
                icon={
                  <BrandIcon name="gravatar" className="size-4 max-sm:hidden" />
                }
              >
                <TruncatedText
                  as="span"
                  text={t('avatarPicker.gravatar')}
                  className="truncate"
                />
              </TabsTrigger>
            </TabsList>
            <TabsContent value="upload" className={PANEL}>
              <input
                ref={inputRef}
                type="file"
                accept={AVATAR_FILE_TYPES.join(',')}
                className="sr-only"
                tabIndex={-1}
                aria-label={t('accountPage.photo.input')}
                data-testid="avatar-picker-input"
                onChange={(e) => {
                  const file = e.target.files?.[0]
                  if (file) void pick(file)
                  e.target.value = ''
                }}
              />
              {image ? (
                <div className="flex min-h-52 flex-col justify-center gap-4">
                  <p className="text-sm text-muted-foreground">
                    {t('avatarPicker.move')}
                  </p>
                  <label className="grid gap-2 text-sm font-medium">
                    {t('avatarPicker.zoom')}
                    <input
                      type="range"
                      min={1}
                      max={AVATAR_ZOOM_MAX}
                      step={0.05}
                      value={view.zoom}
                      onChange={(e) =>
                        setView(
                          clampView(image.width, image.height, {
                            ...view,
                            zoom: Number(e.target.value),
                          }),
                        )
                      }
                      className="h-6 w-full cursor-pointer accent-state-accent"
                    />
                  </label>
                  <Button
                    type="button"
                    variant="outline"
                    className="self-start"
                    onClick={() => inputRef.current?.click()}
                  >
                    {t('avatarPicker.another')}
                  </Button>
                </div>
              ) : (
                <button
                  type="button"
                  onClick={() => inputRef.current?.click()}
                  className={cn(
                    'glass glass-thin flex min-h-52 w-full flex-col items-center justify-center gap-3 rounded-2xl p-4 text-center outline-none focus-visible:ring-2 focus-visible:ring-ring',
                    dragging && 'bg-muted',
                  )}
                >
                  <UploadGlassIcon aria-hidden="true" className="size-10" />
                  <span className="text-sm font-medium">
                    {t('avatarPicker.drop')}
                  </span>
                  <span className="text-xs text-muted-foreground">
                    {t('avatarPicker.fileHint', { max: MAX_MB })}
                  </span>
                </button>
              )}
            </TabsContent>
            <TabsContent value="generated" className={PANEL}>
              <AvatarDesigner
                name={name}
                recipe={recipe}
                onChange={setRecipe}
              />
            </TabsContent>
            {urlSupported ? (
              <TabsContent value="url" className={PANEL}>
                <form
                  className="flex min-h-52 flex-col justify-center gap-3"
                  onSubmit={(e) => {
                    e.preventDefault()
                    void fetchUrl()
                  }}
                >
                  <label htmlFor="avatar-url" className="text-sm font-medium">
                    {t('imageUpload.urlLabel')}
                  </label>
                  <Input
                    id="avatar-url"
                    type="url"
                    inputMode="url"
                    autoComplete="off"
                    value={url}
                    aria-describedby="avatar-url-hint"
                    placeholder={t('imageUpload.urlPlaceholder')}
                    onChange={(e) => setUrl(e.target.value)}
                  />
                  <p
                    id="avatar-url-hint"
                    className="text-xs text-muted-foreground"
                  >
                    {t('avatarPicker.urlHint')}
                  </p>
                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="submit"
                      loading={importUrl.isPending}
                      disabled={url.trim() === ''}
                    >
                      {t('imageUpload.import')}
                    </Button>
                    {/* Reading the clipboard needs HTTPS or localhost. */}
                    {typeof (navigator.clipboard as Clipboard | undefined)
                      ?.readText === 'function' ? (
                      <Button
                        type="button"
                        variant="outline"
                        onClick={() => void paste()}
                      >
                        {t('avatarPicker.paste')}
                      </Button>
                    ) : null}
                  </div>
                  <p role="status" className="text-sm text-tone-success-fg">
                    {imported ? t('avatarPicker.imported') : ''}
                  </p>
                </form>
              </TabsContent>
            ) : null}
            <TabsContent value="gravatar" className={PANEL}>
              <div className="flex min-h-52 flex-col items-center justify-center gap-3 text-center">
                {selfId && gravatarOn ? (
                  <UserAvatar
                    userId={selfId}
                    name={name}
                    size="xl"
                    className="size-20"
                  />
                ) : (
                  <BrandIcon name="gravatar" className="size-14" />
                )}
                <p className="flex items-center gap-1 text-sm text-muted-foreground">
                  {t('avatarPicker.gravatarShort')}
                  <InfoTip label={t('avatarPicker.gravatarTip')}>
                    {t('avatarPicker.gravatarNote')}
                  </InfoTip>
                </p>
                {insecure ? (
                  <p className="text-sm text-muted-foreground">
                    {t('avatarPicker.gravatarNeedsHttps')}
                  </p>
                ) : null}
                <Button
                  type="button"
                  disabled={insecure && !gravatarOn}
                  loading={savePrefs.isPending}
                  variant={gravatarOn ? 'outline' : 'default'}
                  onClick={() => savePrefs.mutate({ gravatar: !gravatarOn })}
                >
                  {gravatarOn
                    ? t('avatarPicker.gravatarStop')
                    : t('avatarPicker.useGravatar')}
                </Button>
              </div>
            </TabsContent>
          </Tabs>
          {error ? (
            <p role="alert" className="mt-3 text-sm text-tone-danger-fg">
              {error}
            </p>
          ) : null}
        </div>
      </div>
      <ModalFooter
        status={
          hasPhoto ? (
            <Button
              type="button"
              variant="ghost"
              className="text-tone-danger-fg"
              loading={remove.isPending}
              onClick={() =>
                remove.mutate(undefined, {
                  onError: (err) => setError(t(imageUploadErrorKey(err))),
                })
              }
            >
              {t('accountPage.photo.remove')}
            </Button>
          ) : null
        }
      >
        {cropping || designing ? (
          <>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t('imageUpload.cancel')}
            </Button>
            <Button
              type="button"
              loading={saving}
              onClick={() => void saveDraft()}
            >
              {t('avatarPicker.save')}
            </Button>
          </>
        ) : (
          <Button type="button" onClick={() => onOpenChange(false)}>
            {t('avatarPicker.done')}
          </Button>
        )}
      </ModalFooter>
    </ModalShell>
  )
}
