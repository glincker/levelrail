import type { ReactNode } from 'react'
import { render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { PolicyRuleEditor } from './PolicyRuleEditor'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children, to }: { children: ReactNode; to: string }) => (
      <a href={to}>{children}</a>
    ),
  }
})

describe('PolicyRuleEditor signature rule', () => {
  it('lists the rule off by default with a link to the signer settings', () => {
    render(
      <AllI18n>
        <PolicyRuleEditor
          modes={{}}
          inputs={{}}
          disabled={false}
          onMode={vi.fn()}
          onInput={vi.fn()}
        />
      </AllI18n>,
    )
    const item = screen.getByText('Require a signed image').closest('li')
    expect(item).not.toBeNull()
    const row = within(item as HTMLElement)
    expect(
      row.getByRole('combobox', { name: /Require a signed image/ }),
    ).toHaveTextContent(/off/i)
    expect(row.getByRole('link')).toHaveAttribute(
      'href',
      '/settings/security-runtime',
    )
  })
})
