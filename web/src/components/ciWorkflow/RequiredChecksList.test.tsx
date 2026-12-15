import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { RequiredChecksList } from './RequiredChecksList'

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('RequiredChecksList', () => {
  it('lists check names and warnings', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json({
            checks: [
              { name: 'levelrail/ci', pipeline: 'ci' },
              { name: 'levelrail/ci / test', pipeline: 'ci', job: 'test' },
            ],
            warnings: ['pipeline "old" is invalid'],
          }),
        ),
      ),
    )
    renderWithQueryI18n(<RequiredChecksList appName="web" />)
    expect(await screen.findByText('levelrail/ci / test')).toBeVisible()
    expect(screen.getByText('pipeline "old" is invalid')).toBeVisible()
  })

  it('shows the error message on failure', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(json({ error: 'forbidden' }, 403))),
    )
    renderWithQueryI18n(<RequiredChecksList appName="web" />)
    expect(await screen.findByRole('alert')).toBeVisible()
  })
})
