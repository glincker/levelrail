import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { ApiExplorerRoute } from './ApiExplorerRoute'
import '@/test/allI18n'

describe('ApiExplorerRoute curl command', () => {
  it('offers the request as curl once its path is complete', async () => {
    const user = userEvent.setup()
    render(
      <ApiExplorerRoute
        route={{
          method: 'GET',
          path: '/api/v1/apps/{name}',
          ability: 'read',
          group: 'apps',
          handler: 'handleGetApp',
        }}
      />,
    )
    await user.click(screen.getByRole('button'))
    expect(screen.queryByText('curl')).not.toBeInTheDocument()
    await user.type(screen.getByLabelText('name'), 'web')
    const summary = screen.getByText('curl', { selector: 'summary' })
    expect(summary.closest('details')?.textContent).toContain(
      `${window.location.origin}/api/v1/apps/web`,
    )
  })
})
