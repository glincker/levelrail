import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { makeDeployment } from '../../test/deploymentFixtures'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { DeployNoteEditor } from './DeployNoteEditor'

vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DeployNoteEditor', () => {
  it('saves the typed note', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response('{}')))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<DeployNoteEditor d={makeDeployment({})} />)
    await userEvent.type(
      screen.getByRole('textbox', { name: 'Deploy note' }),
      'broke checkout',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Save note' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/deploys/dep-aaaaaaaa-1/note',
        expect.objectContaining({
          method: 'PUT',
          body: JSON.stringify({ note: 'broke checkout' }),
        }),
      )
    })
  })
})
