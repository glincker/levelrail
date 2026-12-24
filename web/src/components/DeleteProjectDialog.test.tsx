import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DeleteProjectDialog } from './DeleteProjectDialog'
import commonEn from '../locales/en/common.json'
import { appKeys } from '../queries/apps'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DeleteProjectDialog cascade', () => {
  it('lists members, needs the name and refreshes after a partial delete', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'DELETE')
        return Promise.resolve(
          json(207, {
            failed: [{ kind: 'app', name: 'web', error: 'busy' }],
          }),
        )
      const rows = url.startsWith('/api/v1/apps')
        ? [
            { name: 'web', project_id: 'p1' },
            { name: 'other', project_id: 'p2' },
          ]
        : [{ name: 'main-db', project_id: 'p1' }]
      return Promise.resolve(json(200, rows))
    })
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient()
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={testI18n}>
          <DeleteProjectDialog id="p1" name="shop" open />
        </I18nextProvider>
      </QueryClientProvider>,
    )

    await user.click(screen.getByRole('checkbox'))
    expect(await screen.findByText('main-db')).toBeInTheDocument()
    expect(screen.getByText('web')).toBeInTheDocument()
    expect(screen.queryByText('other')).not.toBeInTheDocument()

    const confirm = screen.getByRole('button', {
      name: commonEn.deleteProject.confirm,
    })
    expect(confirm).toBeDisabled()
    await user.type(screen.getByRole('textbox'), 'shop')
    await user.click(confirm)

    expect(await screen.findByText('app web: busy')).toBeInTheDocument()
    expect(invalidate).toHaveBeenCalledWith({ queryKey: appKeys.list() })
  })
})
