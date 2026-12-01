import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import settingsEn from '../../locales/en/settings.json'
import { OrgBanner } from './OrgDesign'
import { OrgBannerImageControl } from './OrgBannerImageControl'

const removeMutate = vi.fn()

vi.mock('../../queries/organizationProfile', () => ({
  ORG_AVATAR_TYPES: ['image/png', 'image/jpeg'],
  ORG_BANNER_MAX_BYTES: 1048576,
  useUploadOrgBannerImage: () => ({ mutate: vi.fn() }),
  useImportOrgBannerImage: () => ({ mutateAsync: vi.fn() }),
  useRemoveOrgBannerImage: () => ({ mutate: removeMutate, isPending: false }),
}))

function wrap(node: React.ReactNode) {
  const i18n = i18next.createInstance()
  void i18n.use(initReactI18next).init({
    lng: 'en',
    resources: { en: { settings: settingsEn } },
    ns: ['settings'],
    defaultNS: 'settings',
  })
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>{node}</I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('org banner image', () => {
  beforeEach(() => removeMutate.mockClear())

  it('prefers the uploaded image and keeps the preset backdrop', () => {
    const { container } = render(
      <OrgBanner banner="aurora" accent="teal" imageUrl="/x?v=abc" />,
    )
    expect(screen.getByTestId('org-banner-image').getAttribute('src')).toBe(
      '/x?v=abc',
    )
    expect(container.querySelector('[data-org-banner="aurora"]')).toBeTruthy()
  })

  it('renders only the preset when no image exists', () => {
    render(<OrgBanner banner="aurora" accent="teal" />)
    expect(screen.queryByTestId('org-banner-image')).toBeNull()
  })

  it('removes the image on request and hides remove without one', () => {
    const view = wrap(
      <OrgBannerImageControl orgId="o1" hasImage onPreview={vi.fn()} />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Remove image' }))
    expect(removeMutate).toHaveBeenCalledTimes(1)
    view.unmount()
    wrap(
      <OrgBannerImageControl orgId="o1" hasImage={false} onPreview={vi.fn()} />,
    )
    expect(screen.queryByRole('button', { name: 'Remove image' })).toBeNull()
  })

  it('rejects a non-image file with a short message', () => {
    wrap(
      <OrgBannerImageControl orgId="o1" hasImage={false} onPreview={vi.fn()} />,
    )
    const input = screen.getByTestId('org-banner-input')
    fireEvent.change(input, {
      target: { files: [new File(['x'], 'a.gif', { type: 'image/gif' })] },
    })
    expect(screen.getByRole('alert').textContent).toBe(
      'Only PNG or JPEG images work.',
    )
  })

  it('offers From URL and opens the inline field', () => {
    wrap(
      <OrgBannerImageControl orgId="o1" hasImage={false} onPreview={vi.fn()} />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'From URL' }))
    expect(screen.getByLabelText('Image address')).toBeTruthy()
  })
})
