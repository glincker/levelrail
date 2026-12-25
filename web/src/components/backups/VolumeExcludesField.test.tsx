import { useState } from 'react'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { VolumeExcludesField } from './VolumeExcludesField'

function Harness() {
  const [value, setValue] = useState('')
  return (
    <VolumeExcludesField
      app="web"
      volume="data"
      value={value}
      onChange={setValue}
    />
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('measures the typed paths and hides the result once the text changes', async () => {
  const fetchMock = vi.fn<typeof fetch>(() =>
    Promise.resolve(
      new Response(
        JSON.stringify({
          total: { files: 9, bytes: 900 },
          excluded: { files: 3, bytes: 300 },
          rules: [
            { path: 'cache', files: 3, bytes: 300 },
            { path: 'typo', files: 0, bytes: 0 },
          ],
        }),
        { status: 200 },
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  renderWithQueryI18n(<Harness />)
  const button = screen.getByRole('button', { name: 'Check size' })
  expect(button).toBeDisabled()

  await userEvent.type(screen.getByRole('textbox'), 'cache{Enter} typo ')
  await userEvent.click(button)
  expect(await screen.findByText('matches nothing right now')).toBeVisible()
  expect(fetchMock.mock.calls[0]?.[0]).toContain(
    'exclude-check?path=cache&path=typo',
  )

  await userEvent.type(screen.getByRole('textbox'), 'x')
  expect(
    screen.queryByText('matches nothing right now'),
  ).not.toBeInTheDocument()
})
