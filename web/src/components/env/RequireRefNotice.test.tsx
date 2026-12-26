import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { AppDetail } from '../../types/appDetail'
import { RequireRefNotice } from './RequireRefNotice'

vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RequireRefNotice', () => {
  it('offers Make secret only for plain variables', () => {
    const app = {
      name: 'web',
      env: { API_KEY: 'x' },
      require_ref_warnings: [
        'API_KEY holds a literal secret value, but policy',
        'OTHER holds a literal secret value, but policy',
      ],
    } as unknown as AppDetail
    renderWithQueryI18n(<RequireRefNotice app={app} />)
    expect(screen.getAllByRole('button')).toHaveLength(1)
  })
})
