import type { SVGProps } from 'react'
import { BrandIcon } from './BrandIcon'

// Mono variant so the mark follows the text colour; bundled, so it works offline.
export function StudioMark(props: SVGProps<SVGSVGElement>) {
  return <BrandIcon {...props} name="glinr" mono />
}

// ref: 3f3c2fff8fd8
