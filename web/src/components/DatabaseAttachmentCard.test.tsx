import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { CommonI18n } from '../test/commonI18n'
import type { AppDetail } from '../types/appDetail'
import { DatabaseAttachmentCard } from './DatabaseAttachmentCard'

const attach = vi.fn()

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return { ...actual, useNavigate: () => vi.fn() }
})
vi.mock('../queries/apps', () => ({
  useSetAppDatabase: () => ({ mutate: attach, isPending: false }),
  useClearAppDatabase: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('../queries/databases', () => ({
  useDatabases: () => ({ data: [{ name: 'cache', engine: 'redis' }] }),
}))

function wrap(node: ReactNode) {
  return render(<CommonI18n>{node}</CommonI18n>)
}

describe('DatabaseAttachmentCard', () => {
  it('shows the engine variable as placeholder and sends no name', async () => {
    wrap(<DatabaseAttachmentCard app={{ name: 'web' } as AppDetail} />)
    await userEvent.click(screen.getByRole('combobox', { name: 'Database' }))
    await userEvent.click(await screen.findByRole('option', { name: /cache/ }))
    await userEvent.click(
      screen.getByRole('button', { name: 'Env var / field options' }),
    )
    expect(screen.getByLabelText('Env var name')).toHaveAttribute(
      'placeholder',
      'REDIS_URL',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Attach' }))
    expect(attach).toHaveBeenCalledWith(
      { name: 'web', databaseName: 'cache', envVar: undefined, field: 'url' },
      expect.anything(),
    )
  })
})
