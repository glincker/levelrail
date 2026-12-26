import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { AlertTemplatePicker } from './AlertTemplatePicker'

const templates = [
  {
    profile: 'web',
    rules: [
      { name: 'crash loop', kind: 'crash_loop', severity: 'critical' },
      { name: 'high cpu', kind: 'cpu', severity: 'warning' },
    ],
  },
]

function stub(templateStatus: number) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.endsWith('alert-templates')) {
        return Promise.resolve(
          Response.json(templates, { status: templateStatus }),
        )
      }
      return Promise.resolve(
        Response.json(url.endsWith('/alerts') ? [{ name: 'high cpu' }] : []),
      )
    }),
  )
}

describe('AlertTemplatePicker', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists the profile rules and marks existing ones', async () => {
    stub(200)
    renderWithQueryI18n(<AlertTemplatePicker appName="web" />)
    expect(await screen.findByText('crash loop')).toBeInTheDocument()
    expect(await screen.findByText('Already exists')).toBeInTheDocument()
    expect(screen.getAllByText('Already exists')).toHaveLength(1)
  })

  it('still allows Apply when the list fails', async () => {
    stub(500)
    renderWithQueryI18n(<AlertTemplatePicker appName="web" />)
    expect(
      await screen.findByText('Could not list the rules in this template.'),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Add recommended rules' }),
    ).toBeEnabled()
  })
})
