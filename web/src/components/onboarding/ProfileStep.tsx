import { LoadError } from '@/components/LoadError'
import { Suspense, useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { UserGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { SaveStatus, type SaveState } from '@/components/ui/save-status'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { MAX_DISPLAY_NAME } from '../account/profileLimits'
import { ProfilePhotoControl } from '../account/ProfilePhotoControl'
import { AuthInput, AuthInputAction } from '../auth/AuthInput'
import { UserAvatar } from '../account/UserAvatar'
import { useAutoSavePreferences } from '../account/useAutoSavePreferences'
import { useUpdateDisplayName } from '../../queries/myAccess'
import {
  preferencesQueryOptions,
  type Preferences,
} from '../../queries/accountSelf'
import { useSession } from '../../queries/security'

function GravatarRow({ saved }: { saved: Preferences }) {
  const { t } = useTranslation('onboarding')
  const { data: session } = useSession()
  const { draft, patch } = useAutoSavePreferences(saved)
  const id = useId()
  return (
    <div className="flex items-center gap-4 rounded-2xl bg-foreground/4 px-5 py-3">
      <div className="min-w-0 flex-1">
        <label htmlFor={id} className="text-base font-medium">
          {t('profile.gravatar')}
        </label>
        <p className="text-sm text-muted-foreground">
          {t('profile.gravatarHint')}
        </p>
      </div>
      {draft.gravatar ? (
        <UserAvatar
          name={session.display_name || session.username}
          seed={session.username}
          email={session.username}
          gravatar
        />
      ) : null}
      <Switch
        id={id}
        checked={draft.gravatar}
        onCheckedChange={(checked) => patch({ gravatar: checked })}
      />
    </div>
  )
}

/** "maria.lopez@example.com" reads as "Maria Lopez"; null when the username already looks the same. */
function nameFromUsername(username: string): string | null {
  const name = (username.split('@')[0] ?? '')
    .split(/[._-]+/)
    .filter(Boolean)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(' ')
    .slice(0, MAX_DISPLAY_NAME)
  return name === '' || name === username ? null : name
}

function ProfileFields() {
  const { t } = useTranslation('onboarding')
  const { data: session } = useSession()
  const prefs = useQuery(preferencesQueryOptions())
  const update = useUpdateDisplayName()
  const [name, setName] = useState(session.display_name)
  const [photoError, setPhotoError] = useState('')
  const nameId = useId()

  // Saved on blur, so Continue right after typing still keeps the name.
  const commit = (value: string) => {
    const next = value.trim()
    if (next === '' || next === session.display_name) return
    update.mutate(next)
  }
  const empty = name.trim() === ''
  // Only while no real name was chosen: a new account starts with its username.
  const suggestion =
    empty || name.trim() === session.username
      ? nameFromUsername(session.username)
      : null
  const state: SaveState = update.isPending
    ? 'saving'
    : update.isError
      ? 'error'
      : update.isSuccess
        ? 'saved'
        : 'idle'

  const hintId = `${nameId}-hint`

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-5 rounded-2xl bg-foreground/4 p-5">
        <ProfilePhotoControl
          name={name || session.username}
          username={session.username}
          onError={setPhotoError}
        />
        <div className="min-w-0 flex-1 basis-64 space-y-1.5">
          <div className="flex min-h-6 items-center justify-between gap-2">
            <label htmlFor={nameId} className="text-base font-medium">
              {t('profile.name')}
            </label>
            <SaveStatus state={state} />
          </div>
          <AuthInput
            id={nameId}
            icon={UserGlassIcon}
            value={name}
            maxLength={MAX_DISPLAY_NAME}
            autoComplete="name"
            aria-invalid={update.isError || empty}
            aria-describedby={hintId}
            valid={!empty && name.trim() === session.display_name}
            onChange={(e) => setName(e.target.value)}
            onBlur={() => commit(name)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') commit(name)
            }}
            actions={
              empty ? undefined : (
                <AuthInputAction
                  icon={XGlassIcon}
                  label={t('field.clear')}
                  onClick={() => {
                    setName('')
                    document.getElementById(nameId)?.focus()
                  }}
                />
              )
            }
          />
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
            <p
              id={hintId}
              role="status"
              className="text-sm text-muted-foreground"
            >
              {empty
                ? t('profile.nameEmpty')
                : t('profile.photoHint', { username: session.username })}
            </p>
            {suggestion && suggestion !== name.trim() ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  setName(suggestion)
                  commit(suggestion)
                }}
              >
                {t('profile.useName', { name: suggestion })}
              </Button>
            ) : null}
          </div>
          {photoError ? (
            <p role="alert" className="text-sm text-destructive">
              {photoError}
            </p>
          ) : null}
        </div>
      </div>
      {prefs.data ? <GravatarRow saved={prefs.data} /> : null}
      {prefs.isError && !prefs.data ? (
        <LoadError error={prefs.error} onRetry={() => void prefs.refetch()} />
      ) : null}
    </div>
  )
}

/** ProfileStep edits the photo, the display name and the Gravatar opt-in. */
export function ProfileStep() {
  return (
    <Suspense fallback={<Skeleton className="h-48 w-full" />}>
      <ProfileFields />
    </Suspense>
  )
}
