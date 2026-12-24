import { useContext, useEffect } from 'react'
import { BrandContext } from '../lib/brandContext'

// Names the browser tab after what is open, most specific part first. The brand
// is optional so a page rendered without the provider still works.
export function usePageTitle(...parts: (string | undefined)[]): void {
  const product = useContext(BrandContext)?.Name ?? ''
  const title = [...parts, product].filter(Boolean).join(' - ')
  useEffect(() => {
    if (!title) return
    document.title = title
    return () => {
      document.title = product
    }
  }, [title, product])
}

// ref: 01a2e937f8b0
