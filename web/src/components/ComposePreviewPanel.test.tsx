import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ComposePreviewPanel } from './ComposePreviewPanel'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

describe('ComposePreviewPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the source line an error points at', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              valid: false,
              errors: ['compose: parse: yaml: line 3: bad indentation'],
              services: [],
            }),
            { status: 200 },
          ),
        ),
      ),
    )
    renderWithQueryI18n(
      <ComposePreviewPanel
        composeYaml={'services:\n  web:\n   image: nginx'}
        choices={[]}
        onChoicesChange={vi.fn()}
        onComposeChange={vi.fn()}
      />,
    )

    expect(await screen.findByText(/image: nginx/)).toBeInTheDocument()
  })

  it('declares a network the file names but does not declare', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              valid: false,
              errors: [
                'service "web": networks.lan: the network is not declared under the top level networks, declare it with:',
              ],
              services: [],
            }),
            { status: 200 },
          ),
        ),
      ),
    )
    const onComposeChange = vi.fn()
    renderWithQueryI18n(
      <ComposePreviewPanel
        composeYaml={'services: {}\n'}
        choices={[]}
        onChoicesChange={vi.fn()}
        onComposeChange={onComposeChange}
      />,
    )

    await userEvent.click(
      await screen.findByRole('button', { name: 'Declare network lan' }),
    )
    expect(onComposeChange).toHaveBeenCalledWith(
      'services: {}\nnetworks:\n  lan: {}\n',
    )
  })

  it('shows each finding with its code, service and fix labels', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              valid: false,
              services: [],
              findings: [
                {
                  code: 'build',
                  service: 'web',
                  message: 'build: is not supported',
                  blocking: true,
                  fixes: [{ id: 'use_image', label: 'Use a prebuilt image' }],
                },
              ],
            }),
            { status: 200 },
          ),
        ),
      ),
    )
    renderWithQueryI18n(
      <ComposePreviewPanel
        composeYaml={'services:\n  web:\n    build: .'}
        choices={[]}
        onChoicesChange={vi.fn()}
        onComposeChange={vi.fn()}
      />,
    )

    expect(await screen.findByText('Use a prebuilt image')).toBeInTheDocument()
    expect(screen.getByText('build')).toBeInTheDocument()
    expect(screen.getByText('web')).toBeInTheDocument()
  })
})
