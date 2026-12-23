import { describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import ProjectSaveTemplateDialog from './ProjectSaveTemplateDialog'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))

describe('ProjectSaveTemplateDialog', () => {
  it('posts the name to the project route', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(
        new Response(
          JSON.stringify({ id: 'custom-1', name: 'Shop', compose: '' }),
          { status: 201 },
        ),
      )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<ProjectSaveTemplateDialog projectId="proj_1" />)
    await userEvent.click(
      screen.getByRole('button', { name: /save as template/i }),
    )
    await userEvent.type(screen.getByRole('textbox'), 'Shop')
    await userEvent.click(
      screen.getByRole('button', { name: /save template/i }),
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/v1/projects/proj_1/save-as-template')
    expect(init.body).toBe(JSON.stringify({ name: 'Shop' }))
    vi.unstubAllGlobals()
  })
})
