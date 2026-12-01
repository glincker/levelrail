import { useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BadgeCheckGlassIcon,
  CircleAlertGlassIcon,
  KeyGlassIcon,
  LockGlassIcon,
  GlobeGlassIcon,
  PencilGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { InfoTip } from '@/components/ui/info-tip'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useSession } from '../../queries/security'
import { useUpdateDisplayName } from '../../queries/myAccess'
import { passkeysQueryOptions } from '../../queries/passkeys'
import { teamListQueryOptions } from '../../queries/teams'
import { TeamRoleBadge } from '../teams/TeamRoleBadge'
import { MAX_DISPLAY_NAME } from './profileLimits'
import { ImageUrlField } from '../ImageUrlField'
import { useImportMyAvatar } from '../../queries/accountAvatar'
import { ProfilePhotoControl } from './ProfilePhotoControl'

export function ProfileCard() {
  const { t } = useTranslation('settings')
  const { data: session } = useSession()
  const passkeys = useQuery(passkeysQueryOptions()).data
  const teams = useQuery(teamListQueryOptions()).data
  const role = teams?.length === 1 ? teams[0]?.role : undefined
  const update = useUpdateDisplayName()
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [photoError, setPhotoError] = useState('')
  const [urlOpen, setUrlOpen] = useState(false)
  const [urlUnsupported, setUrlUnsupported] = useState(false)
  const importAvatar = useImportMyAvatar()
  const editRef = useRef<HTMLButtonElement>(null)
  const inputId = useId()
  const titleId = useId()
  const name = session.display_name || session.username
  const hasPasskey = (passkeys?.length ?? 0) > 0

  const close = () => {
    setEditing(false)
    update.reset()
    window.requestAnimationFrame(() => editRef.current?.focus())
  }

  const save = () => {
    const next = draft.trim()
    if (next === '' || next === session.display_name) {
      close()
      return
    }
    update.mutate(next, {
      onSuccess: () => {
        close()
        toast.add({ title: t('accountPage.profile.saved'), type: 'success' })
      },
    })
  }

  const verified = session.email_verified
  const VerifiedIcon = verified ? BadgeCheckGlassIcon : CircleAlertGlassIcon
  return (
    <section
      aria-labelledby={titleId}
      className="glinr-surface overflow-hidden"
    >
      <div
        data-org-banner="default"
        data-org-accent="default"
        className="relative h-20"
      >
        <span className="absolute inset-0 bg-gradient-to-b from-background/60 to-transparent" />
        <h2
          id={titleId}
          className="glinr-panel-header absolute top-2 left-3 text-foreground"
        >
          {t('accountPage.profile.title')}
          <InfoTip label={t('accountPage.profile.title')}>
            {t('accountPage.profile.description')}
          </InfoTip>
        </h2>
      </div>
      <div className="flex flex-col items-center gap-3 px-4 pb-4 sm:flex-row sm:items-end">
        <div className="-mt-12">
          <ProfilePhotoControl
            name={name}
            onError={setPhotoError}
            onFromUrl={urlUnsupported ? undefined : () => setUrlOpen(true)}
          />
        </div>
        <div className="min-w-0 flex-1 space-y-1.5 text-center sm:text-left">
          {editing ? (
            <div className="space-y-1">
              <Label htmlFor={inputId} className="sr-only">
                {t('accountPage.profile.displayName')}
              </Label>
              <form
                className="flex max-w-md items-center gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  save()
                }}
              >
                <Input
                  id={inputId}
                  value={draft}
                  maxLength={MAX_DISPLAY_NAME}
                  autoFocus
                  aria-invalid={update.isError}
                  onChange={(e) => setDraft(e.target.value)}
                />
                <Button type="submit" size="sm" disabled={update.isPending}>
                  {update.isPending
                    ? t('accountPage.profile.saving')
                    : t('accountPage.profile.save')}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={close}
                >
                  {t('accountPage.profile.cancel')}
                </Button>
              </form>
              <p className="text-xs text-muted-foreground" aria-live="polite">
                {t('accountPage.profile.counter', {
                  used: draft.length,
                  max: MAX_DISPLAY_NAME,
                })}
              </p>
              {update.isError ? (
                <Alert variant="destructive" className="max-w-md">
                  <TriangleAlertGlassIcon
                    className="text-tone-warning"
                    size="1.7em"
                    aria-hidden="true"
                  />
                  <AlertDescription>
                    {t('accountPage.profile.saveError')}
                  </AlertDescription>
                </Alert>
              ) : null}
            </div>
          ) : (
            <button
              ref={editRef}
              type="button"
              aria-label={t('accountPage.profile.edit')}
              onClick={() => {
                setDraft(session.display_name)
                setEditing(true)
              }}
              className="group inline-flex max-w-full items-center gap-1.5 rounded-md text-xl font-semibold text-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
              <span className="truncate">{name}</span>
              <PencilGlassIcon
                size="1.1em"
                aria-hidden="true"
                className="text-muted-foreground opacity-0 group-hover:opacity-100 group-focus-visible:opacity-100"
              />
            </button>
          )}
          <div className="flex flex-wrap items-center justify-center gap-x-2 gap-y-1 text-sm text-muted-foreground sm:justify-start">
            <span className="truncate">{session.username}</span>
            <Tooltip>
              <TooltipTrigger
                type="button"
                className="rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring"
              >
                <Badge variant={verified ? 'success' : 'muted'}>
                  <VerifiedIcon size="1.3em" aria-hidden="true" />
                  {verified
                    ? t('accountPage.profile.emailVerified')
                    : t('accountPage.profile.emailUnverified')}
                </Badge>
              </TooltipTrigger>
              <TooltipContent>
                {verified
                  ? t('accountPage.profile.emailVerifiedTip')
                  : t('accountPage.profile.emailUnverifiedTip')}
              </TooltipContent>
            </Tooltip>
          </div>
          <ul
            aria-label={t('accountPage.profile.authLabel')}
            className="flex flex-wrap items-center justify-center gap-1.5 sm:justify-start"
          >
            {session.has_password ? (
              <li>
                <Badge variant="muted">
                  <LockGlassIcon size="1.3em" aria-hidden="true" />
                  {t('accountPage.profile.authPassword')}
                </Badge>
              </li>
            ) : null}
            {hasPasskey ? (
              <li>
                <Badge variant="muted">
                  <KeyGlassIcon size="1.3em" aria-hidden="true" />
                  {t('accountPage.profile.authPasskey')}
                </Badge>
              </li>
            ) : null}
            {!session.has_password && !hasPasskey ? (
              <li>
                <Badge variant="muted">
                  <GlobeGlassIcon size="1.3em" aria-hidden="true" />
                  {t('accountPage.profile.authSso')}
                </Badge>
              </li>
            ) : null}
            {role ? (
              <li>
                <TeamRoleBadge role={role} />
              </li>
            ) : null}
          </ul>
          {urlOpen ? (
            <ImageUrlField
              onImport={(url) => importAvatar.mutateAsync(url)}
              onClose={() => setUrlOpen(false)}
              onUnsupported={() => setUrlUnsupported(true)}
            />
          ) : null}
          {photoError ? (
            <p role="alert" className="text-xs text-tone-danger-fg">
              {photoError}
            </p>
          ) : null}
        </div>
      </div>
    </section>
  )
}
