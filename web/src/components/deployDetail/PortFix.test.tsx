import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { detectPortMismatch } from '../../lib/portMismatch'
import { PortFix } from './PortFix'

const mutate = vi.fn()

vi.mock('../../queries/apps', () => ({
  useUpdateApp: () => ({ mutate, isPending: false }),
}))
vi.mock('../../hooks/useRedeployApp', () => ({
  useRedeployApp: () => ({ redeploy: vi.fn(), isPending: false }),
}))
vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))

describe('PortFix', () => {
  it('reads the detected port and saves it', async () => {
    const found = detectPortMismatch(
      'the app listens on port 8080 but the configured port is 3000: change the app port to 8080 and redeploy',
    )
    expect(found).toEqual({ actual: 8080, configured: 3000 })
    render(<PortFix appName="web" port={8080} image="nginx" rerunOf="d1" />)
    await userEvent.click(
      screen.getByRole('button', { name: /deployNext.port.action/ }),
    )
    expect(mutate).toHaveBeenCalledWith(
      { name: 'web', port: 8080 },
      expect.anything(),
    )
  })
})
