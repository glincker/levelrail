import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useUpdateDisplayName } from '../../queries/myAccess'
import { MAX_DISPLAY_NAME } from '../account/profileLimits'

const DISMISS_KEY = 'dashboard.nameprompt.v1'

function wasDismissed(): boolean {
  try {
    return window.localStorage.getItem(DISMISS_KEY) !== null
  } catch {
    return false
  }
}

/** Asks for a display name once; dismissing it keeps the username greeting. */
export function NamePrompt() {
  const { t } = useTranslation('dashboard')
  const update = useUpdateDisplayName()
  const [dismissed, setDismissed] = useState(wasDismissed)
  const [name, setName] = useState('')
  const id = useId()
  if (dismissed) return null
  return (
    <form
      className="flex flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (name.trim()) update.mutate(name.trim())
      }}
    >
      <Label htmlFor={id} className="text-sm text-muted-foreground">
        {t('greeting.namePrompt')}
      </Label>
      <Input
        id={id}
        value={name}
        maxLength={MAX_DISPLAY_NAME}
        autoComplete="name"
        onChange={(e) => {
          setName(e.target.value)
        }}
        className="h-8 w-44"
      />
      <Button
        type="submit"
        size="sm"
        disabled={!name.trim() || update.isPending}
      >
        {t('greeting.nameSave')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => {
          try {
            window.localStorage.setItem(DISMISS_KEY, '1')
          } catch {
            // Blocked storage only means the prompt returns next visit.
          }
          setDismissed(true)
        }}
      >
        {t('greeting.nameDismiss')}
      </Button>
      {update.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {update.error.message}
        </p>
      ) : null}
    </form>
  )
}

// ref: f7a1e232af3d
