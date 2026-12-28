import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { SleepingDatabaseList } from './SleepingDatabaseList'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-query', async (original) => ({
  ...(await original<typeof import('@tanstack/react-query')>()),
  useQuery: () => ({ isError: true, refetch: vi.fn() }),
}))
vi.mock('../LoadError', () => ({ LoadError: () => <p>load failed</p> }))

describe('SleepingDatabaseList', () => {
  it('says the load failed', () => {
    render(<SleepingDatabaseList />)
    expect(screen.getByText('load failed')).toBeTruthy()
  })
})
