import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { AppModelsCard } from './AppModelsCard'

afterEach(() => vi.unstubAllGlobals())

describe('AppModelsCard env prefix', () => {
  it('uppercases input and blocks a prefix the API would reject', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url === '/api/v1/models'
              ? [{ name: 'llm', status: { ready: true } }]
              : [],
          ),
        ),
      ),
    )
    const user = userEvent.setup()
    renderWithQueryI18n(<AppModelsCard appName="web" />)
    await user.click(await screen.findByRole('combobox'))
    await user.click(await screen.findByRole('option', { name: 'llm' }))

    const input = screen.getByRole('textbox', { name: 'Env var prefix' })
    const attach = screen.getByRole('button', { name: 'Attach' })
    await user.type(input, 'my-llm')
    expect(input).toHaveValue('MY-LLM')
    expect(screen.getByRole('alert')).toHaveTextContent('Start with a letter')
    expect(attach).toBeDisabled()

    await user.clear(input)
    await user.type(input, 'my_llm')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(attach).toBeEnabled()
  })
})
