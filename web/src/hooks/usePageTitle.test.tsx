import { renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { BrandContext } from '../lib/brandContext'
import type { Brand } from '../types/brand'
import { usePageTitle } from './usePageTitle'

describe('usePageTitle', () => {
  it('names the resource, section and product, then restores', () => {
    const { unmount } = renderHook(
      () => {
        usePageTitle('web', 'Logs')
      },
      {
        wrapper: ({ children }: { children: ReactNode }) => (
          <BrandContext.Provider value={{ Name: 'Acme' } as Brand}>
            {children}
          </BrandContext.Provider>
        ),
      },
    )
    expect(document.title).toBe('web - Logs - Acme')
    unmount()
    expect(document.title).toBe('Acme')
  })
})
