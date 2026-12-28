import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import backupsEn from '@/locales/en/backups.json'
import { BackupErrorHint } from './BackupErrorHint'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

describe('BackupErrorHint', () => {
  it('explains a known storage error and links to the targets', () => {
    render(
      <AllI18n>
        <BackupErrorHint error="api error NoSuchBucket: gone" />
      </AllI18n>,
    )
    expect(
      screen.getByText(backupsEn.errorHint.bucket, { exact: false }),
    ).toBeInTheDocument()
    expect(screen.getByText(backupsEn.errorHint.link)).toBeInTheDocument()
  })

  it('renders nothing for an unknown error', () => {
    const { container } = render(
      <AllI18n>
        <BackupErrorHint error="exit status 1" />
      </AllI18n>,
    )
    expect(container).toBeEmptyDOMElement()
  })
})
