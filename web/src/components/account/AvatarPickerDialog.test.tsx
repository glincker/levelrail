import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import settingsEn from '../../locales/en/settings.json'
import accountEn from '../../locales/en/account.json'
import { AVATAR_PALETTE_NAMES, AVATAR_STYLES } from '../../lib/generatedAvatar'
import { AvatarPickerDialog } from './AvatarPickerDialog'

vi.mock('../../queries/accountSelf', () => ({
  preferencesQueryOptions: () => ({
    queryKey: ['prefs'],
    queryFn: () => Promise.resolve({ gravatar: false }),
  }),
  useSavePreferences: () => ({ mutate: vi.fn(), isPending: false }),
}))
const { mutateAsync } = vi.hoisted(() => ({
  mutateAsync: vi.fn(() => Promise.resolve()),
}))
vi.mock('../../queries/accountAvatar', () => ({
  ACCOUNT_AVATAR_MAX_BYTES: 262144,
  useSelfAvatarVersion: () => 0,
  useSelfAvatarStyle: () => [null],
  useUploadMyAvatar: () => ({ mutateAsync }),
  useRemoveMyAvatar: () => ({ mutate: vi.fn(), isPending: false }),
  useImportMyAvatar: () => ({ mutateAsync, isPending: false }),
}))
vi.mock('../../queries/security', () => ({
  sessionQueryOptions: () => ({
    queryKey: ['session'],
    queryFn: () => Promise.resolve({ has_avatar: false }),
  }),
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

  it('says Gravatar needs HTTPS on a plain HTTP address', () => {
    vi.stubGlobal('isSecureContext', false)
    setup()
    fireEvent.click(screen.getByRole('tab', { name: 'Gravatar' }))
    expect(screen.getByText(/Gravatar needs HTTPS/)).toBeTruthy()
    expect(
      screen.getByRole('button', { name: settingsEn.avatarPicker.useGravatar }),
    ).toHaveProperty('disabled', true)
    vi.unstubAllGlobals()
  })

  it('rejects a file type the browser cannot crop', async () => {
    setup()
    fireEvent.change(screen.getByTestId('avatar-picker-input'), {
      target: { files: [new File(['x'], 'a.svg', { type: 'image/svg+xml' })] },
    })
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Use a PNG, JPEG, WebP or GIF image.',
    )
  })

  it('opens a dropped image on the crop', async () => {
    const close = vi.fn()
    vi.stubGlobal(
      'createImageBitmap',
      vi.fn(() => Promise.resolve({ width: 400, height: 200, close })),
    )
    const { unmount } = setup()
    fireEvent.drop(screen.getByTestId('avatar-dropzone'), {
      dataTransfer: {
        files: [new File(['x'], 'a.webp', { type: 'image/webp' })],
      },
    })
    expect(await screen.findByTestId('avatar-cropper')).toBeTruthy()
    expect(screen.getByRole('slider', { name: 'Zoom' })).toBeTruthy()
    unmount()
    expect(close).toHaveBeenCalled()
    vi.unstubAllGlobals()
  })

  it('offers every style and color, and shuffles the art', () => {
    setup()
    fireEvent.click(screen.getByRole('tab', { name: 'Generated' }))
    expect(screen.getAllByRole('radio')).toHaveLength(
      AVATAR_STYLES.length + AVATAR_PALETTE_NAMES.length,
    )
    const art = () =>
      Array.from(
        screen
          .getByRole('radio', { name: 'Prism' })
          .parentElement?.querySelectorAll('polygon') ?? [],
        (p) => p.getAttribute('points'),
      ).join(' ')
    const before = art()
    expect(before).not.toBe('')
    fireEvent.click(screen.getByRole('button', { name: 'Shuffle' }))
    expect(art()).not.toBe(before)
  })

  it('imports a link through the server and says so', async () => {
    setup()
    fireEvent.click(screen.getByRole('tab', { name: 'From URL' }))
    fireEvent.change(screen.getByLabelText('Image address'), {
      target: { value: 'https://img.example/a.png' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Import' }))
    expect(
      await screen.findByText('Imported. This is your photo now.'),
    ).toBeTruthy()
    expect(mutateAsync).toHaveBeenCalledWith('https://img.example/a.png')
  })
})
