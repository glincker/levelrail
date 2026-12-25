import { useId, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BadgeCheckGlassIcon,
  CircleAlertGlassIcon,
  PencilGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { HeroRing } from '@/components/ui/page-hero'
import { toast } from '@/components/ui/toast'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useSession } from '../../queries/security'
import { useUpdateDisplayName } from '../../queries/myAccess'
import { teamListQueryOptions } from '../../queries/teams'
import { TeamRoleBadge } from '../teams/TeamRoleBadge'
import { MAX_DISPLAY_NAME } from './profileLimits'
import { ProfilePhotoControl } from './ProfilePhotoControl'
import { Display } from '@/components/ui/typography'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

export function ProfileCard() {
  const { t } = useTranslation('settings')
  const { t: ta } = useTranslation('account')
  const { data: session } = useSession()
  const teams = useQuery(teamListQueryOptions()).data
  const role = teams?.length === 1 ? teams[0]?.role : undefined
  const update = useUpdateDisplayName()
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [photoError, setPhotoError] = useState('')
  const editRef = useRef<HTMLButtonElement>(null)
  const inputId = useId()
  const name = session.display_name || session.username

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

  // The sign-in name can be a plain username, and then there is nothing to verify.
  const hasEmail = session.username.includes('@')
  const verified = session.email_verified
  const VerifiedIcon = verified ? BadgeCheckGlassIcon : CircleAlertGlassIcon
  return (
    <header className="flex items-center gap-4">
      <HeroRing online>
        <ProfilePhotoControl
          name={name}
          username={session.username}
          onError={setPhotoError}
        />
      </HeroRing>
      <div className="min-w-0 flex-1 space-y-1">
        {editing ? (
          <div className="space-y-1">
            <h1 className="sr-only">{name}</h1>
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
              <Button type="button" size="sm" variant="outline" onClick={close}>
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
          <div className="flex min-w-0 items-center gap-1">
            <Display as="h1" className="min-w-0 truncate">
              <ClipReveal text={name} />
              {name}
            </Display>
            <Button
              ref={editRef}
              type="button"
              size="icon-sm"
              variant="ghost"
              aria-label={t('accountPage.profile.edit')}
              onClick={() => {
                setDraft(session.display_name)
                setEditing(true)
              }}
            >
              <PencilGlassIcon size="1.1em" aria-hidden="true" />
            </Button>
          </div>
        )}
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted-foreground">
          {session.username === name ? null : (
            <TruncatedText
              as="span"
              text={session.username}
              className="truncate"
            />
          )}
          {hasEmail ? (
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
          ) : (
            <Badge variant="muted">
              <CircleAlertGlassIcon size="1.3em" aria-hidden="true" />
              {ta('email.noAddress')}
            </Badge>
          )}
          {role ? <TeamRoleBadge role={role} /> : null}
        </div>
        {photoError ? (
          <p role="alert" className="text-xs text-tone-danger-fg">
            {photoError}
          </p>
        ) : null}
      </div>
    </header>
  )
}
