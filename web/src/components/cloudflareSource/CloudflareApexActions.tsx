import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  EllipsisGlassIcon,
  ExternalLinkGlassIcon,
  LinkGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

// The dialog loads on click so the Domains chunk only carries this menu.
const Attach = lazy(() =>
  import('../domainAttach/AttachDialog').then((m) => ({
    default: m.AttachDialog,
  })),
)

// Row menu for a Cloudflare zone not attached to an app: no destructive item.
export function CloudflareApexActions({
  hostname,
  zoneId,
}: Readonly<{ hostname: string; zoneId?: string }>) {
  const { t } = useTranslation('accessSetup')
  const { t: tDomains } = useTranslation('domains')
  const [attaching, setAttaching] = useState(false)
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className="justify-self-end"
              aria-label={tDomains('page.row.actions', { domain: hostname })}
            />
          }
        >
          <EllipsisGlassIcon size="1.4em" />
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onClick={() => setAttaching(true)}>
            <LinkGlassIcon size="1.4em" />
            {t('cloudflareSource.attachApp')}
          </DropdownMenuItem>
          <DropdownMenuItem
            render={
              <Link
                to="/hubs/cloudflare"
                search={{ tab: 'dns', ...(zoneId ? { zone: zoneId } : {}) }}
              />
            }
          >
            <ExternalLinkGlassIcon size="1.4em" />
            {t('cloudflareSource.openHub')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {attaching ? (
        <Suspense fallback={null}>
          <Attach hostname={hostname} onClose={() => setAttaching(false)} />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: dc75631a47a1
