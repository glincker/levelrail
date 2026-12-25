import { BoxGlassIcon } from '@thesvg/ui-react'
import { BrandIcon, isBrandIconName } from '../BrandIcon'

export function ProductMark({ product }: { product: string }) {
  return isBrandIconName(product) ? (
    <BrandIcon name={product} className="mt-0.5 size-4 shrink-0" />
  ) : (
    <BoxGlassIcon
      aria-hidden="true"
      className="mt-0.5 size-4 shrink-0 text-muted-foreground"
    />
  )
}

// ref: d13d2a33ce51
