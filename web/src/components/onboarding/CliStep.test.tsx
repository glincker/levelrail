import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { commandText } from '@/test/commandText'
import { OnboardingFlowContext } from './onboardingContext'
import { flowValue } from './flowValue'
import { Wrap } from './onboardingTestKit'

const generate = vi.fn()
let live = false
let rows: { status: string }[] = []

vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({
    CLIBinaryName: 'levelrail-cli',
    CLIShortName: 'lrail',
    DocsURL: 'https://docs.example.com',
  }),
}))
vi.mock('../../hooks/useCliPairing', () => ({
  formatLeft: () => '4:59',
  useCliPairing: () => ({
    pairing: live
      ? { code: 'ABCD-EF23', server_url: 'https://panel.example.com' }
      : null,
    live,
    expired: false,
    left: 1,
    pending: false,
    generate,
  }),
}))
vi.mock('../../queries/myCredentials', () => ({
  useCliTokenRows: () => ({ data: rows }),
}))

import CliStep from './CliStep'

const goTo = vi.fn()
const show = () =>
  render(
    <Wrap>
      <OnboardingFlowContext.Provider value={flowValue({ goTo })}>
        <CliStep />
      </OnboardingFlowContext.Provider>
    </Wrap>,
  )

beforeEach(() => {
  live = false
  rows = []
  generate.mockClear()
  goTo.mockClear()
})

it('makes a sign in code only on request', () => {
  show()
  expect(generate).not.toHaveBeenCalled()
  expect(screen.getByText('Not connected')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Show my command' }))
  expect(generate).toHaveBeenCalledOnce()
})

it('signs in with the published binary name', () => {
  live = true
  show()
  expect(
    screen.getByText(
      commandText(
        'levelrail-cli login --api-url https://panel.example.com --code ABCD-EF23',
      ),
    ),
  ).toBeInTheDocument()
})

it('ticks connected only for a token that still works', () => {
  rows = [{ status: 'expired' }]
  const first = show()
  expect(screen.queryByText('Connected')).toBeNull()
  first.unmount()
  rows = [{ status: 'active' }]
  show()
  expect(screen.getByText('Connected')).toBeInTheDocument()
})

it('says both names work and links the two guides in a new tab', () => {
  show()
  expect(
    screen.getByText('levelrail-cli and lrail both work.'),
  ).toBeInTheDocument()
  for (const [name, path] of [
    ['CLI guide', 'install-the-cli'],
    ['AI tool guide', 'coding-agents'],
  ]) {
    const link = screen.getByRole('link', { name })
    expect(link.getAttribute('href')).toContain(path)
    expect(link).toHaveAttribute('target', '_blank')
  }
})

it('wraps the install command instead of scrolling sideways', () => {
  show()
  const pre = screen
    .getByText((_, el) => el?.tagName === 'SPAN' && el.textContent === 'curl')
    .closest('pre')
  expect(pre).toHaveClass('whitespace-pre-wrap')
})
