import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ComposeDownDialog } from './ComposeStackDialogs'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))

describe('ComposeDownDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the volumes that are kept, then deleted once ticked', async () => {
    const user = userEvent.setup()
    renderWithQueryI18n(
      <ComposeDownDialog
        appId="web"
        services={[
          {
            key: 'db',
            name: 'web-db',
            image: 'postgres:16',
            replicas: 1,
            ready: 'True',
            volumes: ['web-db-data:/var/lib/postgresql/data'],
          },
        ]}
      />,
    )

    await user.click(screen.getByRole('button', { name: /down/i }))
    expect(
      await screen.findByText('Volumes kept: web-db-data'),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('checkbox'))
    expect(screen.getByText('Volumes deleted: web-db-data')).toBeInTheDocument()
  })

  it('reopens with volumes unticked and no old error', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'stack busy' }), {
            status: 409,
          }),
        ),
      ),
    )
    renderWithQueryI18n(<ComposeDownDialog appId="web" />)

    await user.click(screen.getByRole('button', { name: /down/i }))
    await user.click(await screen.findByRole('checkbox'))
    const buttons = screen.getAllByRole('button', { name: /down|remove/i })
    await user.click(buttons[buttons.length - 1] as HTMLElement)
    await screen.findByText('stack busy')
    await user.click(screen.getByRole('button', { name: /cancel/i }))
    await user.click(screen.getByRole('button', { name: /down/i }))

    expect(await screen.findByRole('checkbox')).not.toBeChecked()
    expect(screen.queryByText('stack busy')).not.toBeInTheDocument()
  })
})
