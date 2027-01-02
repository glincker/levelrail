import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewAppI18n } from '../../test/newAppI18n'
import { DeployLinkDialog } from './DeployLinkDialog'

vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Levelrail' }),
}))
vi.mock('../../lib/serverAddress', () => ({
  useServerBase: () => ({ base: 'https://dash.example.com', known: true }),
}))
const copyText = vi.fn((_value: string, done: () => void) => {
  done()
  return Promise.resolve()
})
vi.mock('@/lib/clipboard', () => ({
  copyText: (value: string, done: () => void) => copyText(value, done),
}))

function renderDialog() {
  render(
    <NewAppI18n>
      <DeployLinkDialog open onOpenChange={vi.fn()} />
    </NewAppI18n>,
  )
}

const repoField = () => screen.getByLabelText('Repository URL')

describe('DeployLinkDialog', () => {
  afterEach(() => {
    copyText.mockClear()
  })

  it('refuses a repository URL with credentials and builds no link', async () => {
    renderDialog()
    await userEvent.type(repoField(), 'https://user:pw@github.com/o/a')

    expect(
      screen.queryByText(
        'Enter an https or ssh git URL without a username or password.',
      ),
    ).not.toBeNull()
    expect(screen.queryByRole('button', { name: 'Copy Link' })).toBeNull()
  })

  it('flags a bad branch and app name', async () => {
    renderDialog()
    await userEvent.type(repoField(), 'https://github.com/o/a')
    await userEvent.type(screen.getByLabelText('Branch (optional)'), 'a..b')
    await userEvent.type(screen.getByLabelText('App name (optional)'), 'Bad_1')

    expect(screen.queryByText('Use a plain branch or tag name.')).not.toBeNull()
    expect(
      screen.queryByText('Use lowercase letters, digits and hyphens.'),
    ).not.toBeNull()
    expect(screen.queryByRole('button', { name: 'Copy Link' })).toBeNull()
  })

  it('copies the built link and confirms it', async () => {
    renderDialog()
    await userEvent.type(repoField(), 'https://github.com/o/a')
    await userEvent.click(screen.getByRole('button', { name: 'Copy Link' }))

    expect(copyText.mock.calls[0]?.[0]).toBe(
      'https://dash.example.com/deploy?repo=https%3A%2F%2Fgithub.com%2Fo%2Fa',
    )
    expect(screen.queryByRole('button', { name: 'Copied Link' })).not.toBeNull()
  })

  it('falls back to a text badge when the image fails to load', () => {
    renderDialog()
    fireEvent.error(screen.getByRole('img', { name: 'Deploy to Levelrail' }))

    expect(
      screen.queryByRole('img', { name: 'Deploy to Levelrail' }),
    ).toBeNull()
    expect(screen.queryByText('Deploy to Levelrail')).not.toBeNull()
  })
})
