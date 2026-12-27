import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { MigrateStart } from './MigrateStart'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../AppImportWizard', () => ({ AppImportWizard: () => null }))
vi.mock('../PlatformImportCard', () => ({
  PlatformImportCard: () => <p>platform-card</p>,
}))
vi.mock('../MigrationHub', () => ({ MigrationHub: () => <p>hub</p> }))
vi.mock('../BrandIcon', () => ({ BrandIcon: () => null }))
vi.mock('../HelpLink', () => ({ HelpLink: () => null }))

describe('MigrateStart', () => {
  it('offers the other ways as visible buttons', async () => {
    const user = userEvent.setup()
    render(<MigrateStart source="coolify" onPick={vi.fn()} />)
    const platform = await screen.findByRole('button', {
      name: 'platformImport.connectTitle',
    })
    expect(platform.closest('details')).toBeNull()
    expect(screen.queryByText('platform-card')).toBeNull()
    await user.click(platform)
    expect(await screen.findByText('platform-card')).toBeTruthy()
    await user.click(
      screen.getByRole('button', {
        name: 'start.source.databases',
        expanded: false,
      }),
    )
    expect(await screen.findByText('hub')).toBeTruthy()
  })
})
