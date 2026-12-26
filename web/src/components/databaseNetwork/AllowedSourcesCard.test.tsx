import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllowedSourcesCard } from './AllowedSourcesCard'
import type { DatabaseNetwork } from '../../types/databaseAccess'

const h = vi.hoisted(() => ({ remove: vi.fn() }))

vi.mock('react-i18next', async (orig) => ({
  ...(await orig<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../queries/databaseAccess', () => {
  const idle = { mutate: vi.fn(), isPending: false }
  return {
    usePreviewRules: () => idle,
    useApplyRules: () => idle,
    useRemoveRules: () => ({ ...idle, mutate: h.remove }),
  }
})

const network = {
  published: { host_port: 5432 },
  rules: {
    active: true,
    can_restrict: true,
    allow: [{ source: '203.0.113.7', description: '' }],
  },
} as unknown as DatabaseNetwork

describe('AllowedSourcesCard', () => {
  it('clears the rules only after confirming', () => {
    render(<AllowedSourcesCard databaseName="db" network={network} />)
    fireEvent.click(screen.getByRole('button', { name: 'rules.clear' }))
    expect(h.remove).not.toHaveBeenCalled()
    expect(screen.getByText('rules.clearBody')).toBeTruthy()
    fireEvent.click(
      screen.getAllByRole('button', { name: 'rules.clear' }).at(-1)!,
    )
    expect(h.remove).toHaveBeenCalled()
  })
})
