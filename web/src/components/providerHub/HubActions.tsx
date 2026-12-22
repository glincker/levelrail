import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { EllipsisGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import type { ProviderHub } from '@/lib/providerHub'
import { HubCredentialDialog } from './HubCredentialDialog'
import { HubDisconnectDialog, HubUninstallDialog } from './HubConfirmDialogs'
import {
  activeServerCount,
  hubActionReason,
  visibleHubActions,
  type HubAction,
} from './hubActionRules'

/** Actions menu plus the dialogs it opens; `requested` opens one from the palette. */
export function HubActions({
  hub,
  requested,
  onRequestedHandled,
}: {
  hub: ProviderHub
  requested?: HubAction
  onRequestedHandled?: () => void
}) {
  const { t } = useTranslation('extensions', { keyPrefix: 'hubActions' })
  const triggerRef = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState<HubAction | null>(null)
  // A palette request opens its dialog once; the handled callback clears the URL param.
  const [seen, setSeen] = useState<HubAction | undefined>(undefined)
  if (requested !== seen) {
    setSeen(requested)
    if (requested && hubActionReason(hub, requested) === null)
      setOpen(requested)
  }
  useEffect(() => {
    if (requested) onRequestedHandled?.()
  }, [requested, onRequestedHandled])
  const dialog = {
    hub,
    returnFocusRef: triggerRef,
  }
  const set = (a: HubAction) => (o: boolean) => setOpen(o ? a : null)
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              ref={triggerRef}
              variant="outline"
              size="sm"
              aria-label={t('menu')}
              className="max-sm:min-h-8 max-sm:min-w-8"
            />
          }
        >
          <EllipsisGlassIcon size="1.4em" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-56">
          {visibleHubActions(hub).map((a) => {
            const why = hubActionReason(hub, a)
            return (
              <DropdownMenuItem
                key={a}
                disabled={why !== null}
                onClick={() => setOpen(a)}
                className="flex-col items-start gap-0"
              >
                <span>{t(`${a}.menu`)}</span>
                {why ? (
                  <span className="text-xs text-muted-foreground">
                    {t(`reason.${why}`, { count: activeServerCount(hub) })}
                  </span>
                ) : null}
              </DropdownMenuItem>
            )
          })}
        </DropdownMenuContent>
      </DropdownMenu>
      <HubCredentialDialog
        {...dialog}
        mode={open === 'update' ? 'update' : 'rotate'}
        open={open === 'rotate' || open === 'update'}
        onOpenChange={set(open === 'update' ? 'update' : 'rotate')}
      />
      <HubDisconnectDialog
        {...dialog}
        open={open === 'disconnect'}
        onOpenChange={set('disconnect')}
      />
      {hub.plugin ? (
        <HubUninstallDialog
          {...dialog}
          open={open === 'uninstall'}
          onOpenChange={set('uninstall')}
        />
      ) : null}
    </>
  )
}

// ref: 706f80acb86e
