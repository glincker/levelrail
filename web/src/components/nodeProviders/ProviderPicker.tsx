import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { BrandIcon, isBrandIconName } from '@/components/BrandIcon'
import { nodeProviderBrand } from '../../lib/providerBrands'
import { isProviderConnected } from '../../lib/providerConnectionState'
import type { NodeProviderResource } from '../../types/nodeProvision'
import { providerNameKey } from './providerKeys'

// One menu for every "Connect a cloud" action so the choice is explicit, never a guess.
export function ProviderPicker({
  providers,
  label,
  variant = 'default',
  onPick,
}: {
  /** Undefined while the list loads; the trigger stays in place but disabled. */
  providers: NodeProviderResource[] | undefined
  label: string
  variant?: 'default' | 'outline'
  onPick: (provider: string) => void
}) {
  const { t } = useTranslation(['settings', 'nodes'])
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            size="sm"
            variant={variant}
            disabled={!providers || providers.length === 0}
            aria-haspopup="menu"
          />
        }
      >
        <PlusGlassIcon size="1.4em" aria-hidden="true" />
        {label}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {(providers ?? []).map((p) => {
          const key = providerNameKey(p.provider)
          const brand = nodeProviderBrand(p.provider)
          return (
            <DropdownMenuItem
              key={p.provider}
              onClick={() => {
                onPick(p.provider)
              }}
            >
              {isBrandIconName(brand) ? (
                <BrandIcon name={brand} className="size-4" />
              ) : null}
              {key ? t(key) : p.provider}
              {isProviderConnected(p) ? (
                <span className="ml-auto text-xs text-muted-foreground">
                  {t('nodeProviders.connected')}
                </span>
              ) : null}
            </DropdownMenuItem>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// ref: fc7798b87456
