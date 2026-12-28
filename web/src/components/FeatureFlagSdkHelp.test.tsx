import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { FeatureFlagSdkHelp } from './FeatureFlagSdkHelp'

// The docs link needs the brand provider, which is not under test here.
vi.mock('@/components/HelpLink', () => ({
  HelpLink: ({ label }: { label: string }) => <a href="/help">{label}</a>,
}))

describe('FeatureFlagSdkHelp', () => {
  it('shows this server and only a token placeholder', async () => {
    const { container } = await renderInRouter(<FeatureFlagSdkHelp />)
    await userEvent.click(
      screen.getByRole('button', { name: /openfeature/i }),
    )
    expect(screen.getByText(window.location.origin)).toBeInTheDocument()
    expect(
      screen.getByText('Authorization: Bearer <token>'),
    ).toBeInTheDocument()
    expect(container.textContent).not.toMatch(/Bearer (?!<token>|\$TOKEN)\S/)
    expect(screen.getByText(/server side/i)).toBeInTheDocument()
  })
})
