import { useState } from 'react'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useDeployDetailT } from './useDeployDetailT'

/** Offers a desktop notification so a long deploy can be left in another tab. */
export function NotifyWhenDone() {
  const { t } = useDeployDetailT()
  const [permission, setPermission] = useState(() =>
    typeof Notification === 'undefined' ? null : Notification.permission,
  )
  if (permission === null) return null
  if (permission !== 'default') {
    return (
      <p className="text-xs text-muted-foreground" role="status">
        {t(permission === 'granted' ? 'notify.on' : 'notify.blocked')}
      </p>
    )
  }
  return (
    <Button
      type="button"
      variant="outline"
      size="xs"
      className="self-start"
      onClick={() => {
        void Notification.requestPermission().then(setPermission)
      }}
    >
      <BellGlassIcon size="1.4em" aria-hidden="true" />
      {t('notify.ask')}
    </Button>
  )
}

// ref: 732890941d7f
