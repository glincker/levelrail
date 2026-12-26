import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EnvironmentFormDialog } from './EnvironmentFormDialog'
import type { GlobalEnvironment } from '../../types/environment'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

async function closed() {
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
}

describe('EnvironmentFormDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('opens empty again after a create', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify({ name: 'qa' }))),
      ),
    )
    renderWithQueryI18n(
      <EnvironmentFormDialog trigger={<button type="button">open</button>} />,
    )

    await user.click(screen.getByRole('button', { name: 'open' }))
    await user.type(await screen.findByLabelText('Name'), 'qa')
    await user.click(screen.getByRole('button', { name: /save/i }))
    await closed()
    await user.click(screen.getByRole('button', { name: 'open' }))

    expect(await screen.findByLabelText('Name')).toHaveValue('')
  })

  it('shows the stored name again after a cancelled edit', async () => {
    const user = userEvent.setup()
    const environment = {
      id: 'env_1',
      name: 'staging',
      kind: 'custom',
      protected: false,
    } as GlobalEnvironment
    renderWithQueryI18n(
      <EnvironmentFormDialog
        environment={environment}
        trigger={<button type="button">open</button>}
      />,
    )

    await user.click(screen.getByRole('button', { name: 'open' }))
    await user.type(await screen.findByLabelText('Name'), '-old')
    await user.click(screen.getByRole('button', { name: /cancel/i }))
    await closed()
    await user.click(screen.getByRole('button', { name: 'open' }))

    expect(await screen.findByLabelText('Name')).toHaveValue('staging')
  })
})
