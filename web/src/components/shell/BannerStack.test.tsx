import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { BannerStack } from './BannerStack'
import type { BannerKind } from './banners/bannerRegistry'
import { ShellNotice } from './banners/ShellNotice'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: { count?: number; title?: string }) =>
      o?.count === undefined
        ? key.replace('shell.banner.', '') + (o?.title ? ` ${o.title}` : '')
        : `+${String(o.count)} more`,
  }),
}))

afterEach(cleanup)

function Source({ kind, text }: { kind: BannerKind; text: string }) {
  const [gone, setGone] = useState(false)
  return gone ? null : (
    <ShellNotice
      kind={kind}
      tone="info"
      icon={null}
      text={text}
      onDismiss={() => setGone(true)}
    />
  )
}

const info = <Source key="i" kind="localMode" text="local" />
const upgrade = <Source key="u" kind="vacation" text="freeze" />
const recovery = <Source key="r" kind="accountRecovery" text="recovery" />
const docker = <Source key="d" kind="docker" text="docker" />
const signIn = <Source key="s" kind="signInApproval" text="sign-in" />

const rows = () =>
  [...screen.getByRole('region').querySelectorAll('[data-notice]')].map((el) =>
    el.getAttribute('data-notice'),
  )

describe('BannerStack', () => {
  it('orders by priority, whatever order the sources mount in', () => {
    render(<BannerStack>{[info, upgrade, recovery]}</BannerStack>)
    expect(rows()).toEqual(['accountRecovery'])
    expect(screen.getByRole('button', { name: '+2 more' })).toBeInTheDocument()
  })

  it('adds a second row only when both top notices are urgent', () => {
    const view = render(<BannerStack>{[info, docker, recovery]}</BannerStack>)
    expect(rows()).toEqual(['docker'])
    view.rerender(<BannerStack>{[info, docker, recovery, signIn]}</BannerStack>)
    expect(rows()).toEqual(['signInApproval', 'docker'])
    expect(screen.getByRole('button', { name: '+2 more' })).toBeInTheDocument()
  })

  it('promotes the next notice on dismiss and keeps focus in the slot', async () => {
    render(<BannerStack>{[info, recovery]}</BannerStack>)
    await userEvent.click(screen.getByRole('button', { name: 'dismiss' }))
    expect(rows()).toEqual(['localMode'])
    expect(screen.getByRole('region')).toHaveFocus()
    expect(screen.queryByRole('button', { name: /more/ })).toBeNull()
  })

  it('never offers to dismiss a sign-in approval, even when the source asks', () => {
    render(<BannerStack>{[signIn]}</BannerStack>)
    expect(rows()).toEqual(['signInApproval'])
    expect(screen.queryByRole('button', { name: 'dismiss' })).toBeNull()
  })

  it('lists the rest and announces what takes the slot', async () => {
    const view = render(<BannerStack>{[info, recovery]}</BannerStack>)
    await userEvent.click(screen.getByRole('button', { name: '+1 more' }))
    expect(
      within(await screen.findByRole('dialog')).getByText('local'),
    ).toBeInTheDocument()
    view.rerender(<BannerStack>{[info, recovery, signIn]}</BannerStack>)
    expect(document.querySelector('[aria-live="assertive"]')).toHaveTextContent(
      'sign-in',
    )
  })

  it('renders nothing when no source has a notice', () => {
    render(<BannerStack>{null}</BannerStack>)
    expect(screen.queryByRole('region')).toBeNull()
  })
})
