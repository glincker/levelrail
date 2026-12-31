import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { InviteCreatedModal } from './InviteCreatedModal'
import connectSetupEn from '../../locales/en/connectSetup.json'
import { createTestQueryClient } from '@/test/testQueryClient'

await i18next.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { connectSetup: connectSetupEn } },
})

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  Link: ({
    children,
    to,
    ...rest
  }: {
    children?: ReactNode
    to?: string
  } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderModal(
  link: string,
  onOpenChange = vi.fn(),
  emailQueued?: boolean,
) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.reject(new Error('offline'))),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <InviteCreatedModal
        open
        onOpenChange={onOpenChange}
        invite={
          {
            email: 'a@example.com',
            role: 'viewer',
            link,
            email_queued: emailQueued,
            created_at: '2026-01-01T00:00:00Z',
            expires_at: '2026-01-08T00:00:00Z',
          } as Parameters<typeof InviteCreatedModal>[0]['invite']
        }
      />
    </QueryClientProvider>,
  )
  return onOpenChange
}

describe('InviteCreatedModal', () => {
  it('offers to set a dashboard domain for a private link', async () => {
    const onOpenChange = renderModal('http://192.168.1.10:8080/invite/x')
    const fix = screen.getByRole('link', { name: /dashboard domain/i })
    expect(fix.getAttribute('href')).toBe('/domains')
    await userEvent.click(fix)
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })
  it('shows the whole link and its expiry without another press', () => {
    renderModal('https://dash.example.com/invite/x')
    expect(screen.getByText('https://dash.example.com/invite/x')).toBeTruthy()
    expect(screen.getByText(/^Expires .*2026/)).toBeTruthy()
  })
  it('ignores an outside press but closes on Escape', async () => {
    const onOpenChange = renderModal('https://dash.example.com/invite/x')
    await userEvent.click(
      document.querySelector<HTMLElement>('[data-slot="dialog-overlay"]')!,
    )
    expect(onOpenChange).not.toHaveBeenCalled()
    await userEvent.keyboard('{Escape}')
    expect(onOpenChange.mock.calls[0]?.[0]).toBe(false)
  })
  it('says to share the link when the server emailed nothing', () => {
    renderModal('https://dash.example.com/invite/x', vi.fn(), false)
    expect(screen.getByText(/No email was sent/)).toBeInTheDocument()
  })
  it('shows no fix for a public HTTPS link', () => {
    renderModal('https://dash.example.com/invite/x')
    expect(screen.queryByRole('link', { name: /dashboard domain/i })).toBeNull()
  })
})
