import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import settingsEn from '../../locales/en/settings.json'
import accountEn from '../../locales/en/account.json'
import { AvatarPickerDialog } from './AvatarPickerDialog'

vi.mock('../../queries/accountSelf', () => ({
  preferencesQueryOptions: () => ({
    queryKey: ['prefs'],
    queryFn: () => Promise.resolve({ gravatar: false }),
  }),
  useSavePreferences: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('../../queries/teams', () => ({
  teamListQueryOptions: () => ({
    queryKey: ['teams'],
    queryFn: () => Promise.resolve([]),
  }),
  teamMembersQueryOptions: () => ({
    queryKey: ['members'],
    queryFn: () => Promise.resolve([]),
  }),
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
        <AvatarPickerDialog
          open
          onOpenChange={vi.fn()}
          name="Ann Lee"
          username="ann@example.com"
          urlSupported
          onUrlUnsupported={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('AvatarPickerDialog', () => {
  it('shows the current source chip and four tabs with full-word names', () => {
    setup()
    expect(screen.getByTestId('avatar-source').textContent).toContain(
      'generated avatar',
    )
    expect(screen.getAllByRole('tab')).toHaveLength(4)
    expect(screen.getByRole('tab', { name: 'From URL' })).toBeTruthy()
  })

  it('rejects a non-image file in the drop zone', () => {
    setup()
    fireEvent.change(screen.getByTestId('avatar-picker-input'), {
      target: { files: [new File(['x'], 'a.gif', { type: 'image/gif' })] },
    })
    expect(screen.getByRole('alert').textContent).toBe(
      'Only PNG or JPEG images work.',
    )
  })

  it('lists the six generated styles as radios', () => {
    setup()
    fireEvent.click(screen.getByRole('tab', { name: 'Generated' }))
    expect(screen.getAllByRole('radio')).toHaveLength(6)
  })
})
