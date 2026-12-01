import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import settingsEn from '../../locales/en/settings.json'
import accountEn from '../../locales/en/account.json'
import { ProfileCard } from './ProfileCard'

vi.mock('../../queries/security', () => ({
  useSession: () => ({
    data: {
      username: 'ann@example.com',
      display_name: 'Ann Lee',
      has_password: true,
      email_verified: false,
      expires_at: '',
    },
  }),
}))
vi.mock('../../queries/myAccess', () => ({
  useUpdateDisplayName: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
}))
vi.mock('../../queries/passkeys', () => ({
  passkeysQueryOptions: () => ({
    queryKey: ['pk'],
    queryFn: () => Promise.resolve([{ id: 'p1' }]),
  }),
}))
vi.mock('../../queries/teams', () => ({
  teamListQueryOptions: () => ({
    queryKey: ['teams'],
    queryFn: () => Promise.resolve([]),
  }),
}))
vi.mock('./ProfilePhotoControl', () => ({
  ProfilePhotoControl: () => <div data-testid="photo" />,
}))

function setup() {
  const i18n = i18next.createInstance()
  void i18n.use(initReactI18next).init({
    lng: 'en',
    resources: { en: { settings: settingsEn, account: accountEn } },
    ns: ['settings', 'account'],
    defaultNS: 'settings',
  })
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <ProfileCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('ProfileCard', () => {
  it('shows name, email, unverified chip and the password method', () => {
    setup()
    expect(screen.getByText('Ann Lee')).toBeTruthy()
    expect(screen.getByText('ann@example.com')).toBeTruthy()
    expect(screen.getByText('Unverified')).toBeTruthy()
    expect(screen.getByText('Password')).toBeTruthy()
  })

  it('edits the display name inline', () => {
    setup()
    fireEvent.click(screen.getByRole('button', { name: 'Edit display name' }))
    expect(screen.getByLabelText('Display name')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByLabelText('Display name')).toBeNull()
  })
})
