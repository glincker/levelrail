import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { GuidedEmptyState } from './GuidedEmptyState'

vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ cli_name: 'levelrail' }),
}))
vi.mock('../../lib/cliCommand', () => ({
  cliCommand: (_brand: unknown, args: string) => `levelrail ${args}`,
}))
vi.mock('@/components/ui/code-block', () => ({
  CodeBlock: ({ code }: { code: string }) => <code>{code}</code>,
}))

it('shows the CLI line without opening anything', () => {
  const { container } = render(
    <GuidedEmptyState
      total={0}
      icon={null}
      title="No apps"
      description="Add one"
      action={<button type="button">Create</button>}
      cliArgs="apps create"
    />,
  )
  expect(screen.getByText('levelrail apps create')).toBeTruthy()
  expect(container.querySelector('details')).toBeNull()
})
