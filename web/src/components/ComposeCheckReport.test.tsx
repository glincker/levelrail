import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { composeBody } from '../queries/composeStack'
import type { ComposePreview } from '../types/compose'
import type { PortChoice } from '../types/composeChoices'
import { ComposeCheckReport } from './ComposeCheckReport'
import { ComposePreviewPanel } from './ComposePreviewPanel'

const web: PortChoice = { service: 'web', container_port: 80, mode: 'domain' }
const dns: PortChoice = {
  service: 'dns',
  container_port: 53,
  protocol: 'udp',
  mode: 'keep',
  host_port: 53,
}

const preview: ComposePreview = {
  valid: true,
  verdict: 'blocked',
  services: [
    { key: 'web', image: 'nginx', ports: [{ suggestion: web }] },
    { key: 'dns', image: 'dns', ports: [{ suggestion: dns }] },
  ],
  items: [
    {
      id: 'port:web/80/tcp',
      code: 'host_port_in_use',
      status: 'choice',
      message: 'Port 80 is taken',
      fix: {
        summary: 'Pick another',
        options: [
          { label: 'do not publish', choice: { ...web, mode: 'skip' } },
        ],
      },
    },
    {
      id: 'choices',
      code: 'invalid_port_choice',
      status: 'blocked',
      message:
        'publishing on the local network is not available yet, use private or public',
    },
  ],
  next_steps: [
    {
      code: 'old_proxy',
      message: 'Take over the old proxy',
      command: 'levelrail-cli import takeover plan',
    },
  ],
}

function report(choices: PortChoice[] = []) {
  const onChange = vi.fn<(next: PortChoice[]) => void>()
  renderWithQueryI18n(
    <ComposeCheckReport
      data={preview}
      choices={choices}
      onChoicesChange={onChange}
    />,
  )
  return onChange
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ComposeCheckReport', () => {
  it('shows the verdict, the refusal and next steps, with no lan option', () => {
    report()
    expect(screen.getByRole('status').textContent).toMatch(/blocked/i)
    expect(screen.getByText(/local network is not available/)).toBeTruthy()
    expect(screen.getByText('levelrail-cli import takeover plan')).toBeTruthy()
    expect(screen.queryByRole('option', { name: /lan/i })).toBeNull()
  })

  it('applies a fix in one click', () => {
    const onChange = report()
    fireEvent.click(screen.getByRole('button', { name: 'do not publish' }))
    expect(onChange).toHaveBeenCalledWith([{ ...web, mode: 'skip' }])
  })

  it('offers no domain for a UDP port and applies no suggestion on its own', () => {
    const onChange = report()
    const udp = screen.getByRole('combobox', { name: /dns 53\/udp/ })
    expect(udp.querySelector('option[value="domain"]')).toBeNull()
    expect(onChange).not.toHaveBeenCalled()
  })

  it('asks before opening a port to the internet', () => {
    const onChange = report([{ ...web, mode: 'keep', bind: 'private' }])
    fireEvent.change(
      screen.getByRole('combobox', { name: /Who can reach web 80/ }),
      { target: { value: 'public' } },
    )
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Make public' }))
    expect(onChange).toHaveBeenCalledWith([
      { ...web, mode: 'keep', bind: 'public' },
    ])
  })

  it('sends choices in an envelope and plain YAML without them', () => {
    expect(composeBody('a: 1').body).toBe('a: 1')
    expect(JSON.parse(composeBody('a: 1', [web]).body)).toEqual({
      compose_yaml: 'a: 1',
      choices: [web],
    })
  })

  it('posts the choices with the preview', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify(preview))),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <ComposePreviewPanel
        composeYaml="services: {}"
        choices={[web]}
        onChoicesChange={() => undefined}
        onComposeChange={() => undefined}
      />,
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(fetchMock.mock.calls[0]?.[1]?.body).toContain('"choices"')
  })
})
