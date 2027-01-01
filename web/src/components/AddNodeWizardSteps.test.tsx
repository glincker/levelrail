import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import {
  BootstrapScriptSelect,
  SSHProvisionProgress,
} from './AddNodeWizardSteps'

describe('SSHProvisionProgress failure', () => {
  it('shows the fix line, the check command and Try again', async () => {
    const onRetry = vi.fn()
    renderWithQueryI18n(
      <SSHProvisionProgress
        status="failed"
        detectedOS={undefined}
        detectedArch={undefined}
        log={undefined}
        failureReason="sshprovision: dial 10.0.0.5:22: connection refused"
        target={{ host: '10.0.0.5', user: 'root', port: '22' }}
        onRetry={onRetry}
      />,
    )
    expect(await screen.findByText(/Check the address/)).toBeTruthy()
    expect(screen.getByText(/nc -vz 10\.0\.0\.5 22/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(onRetry).toHaveBeenCalledOnce()
  })
})

describe('BootstrapScriptSelect', () => {
  it('defaults to none and reports the picked script', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify([{ id: 'bs_1', name: 'harden' }])),
        ),
      ),
    )
    const onChange = vi.fn()
    renderWithQueryI18n(<BootstrapScriptSelect value="" onChange={onChange} />)
    fireEvent.change(await screen.findByRole('combobox'), {
      target: { value: 'bs_1' },
    })
    expect(onChange).toHaveBeenCalledWith('bs_1')
    vi.unstubAllGlobals()
  })

  it('offers a retry when the scripts cannot be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
      ),
    )
    renderWithQueryI18n(<BootstrapScriptSelect value="" onChange={vi.fn()} />)
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
    vi.unstubAllGlobals()
  })
})
