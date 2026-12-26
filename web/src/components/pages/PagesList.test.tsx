import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { PagesList } from './PagesList'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: (p: { children: ReactNode }) => <a href="#site">{p.children}</a>,
}))
vi.mock('@tanstack/react-query', () => ({
  useQuery: () => ({ data: [] }),
}))
vi.mock('../../queries/apps', () => ({ appListQueryOptions: () => ({}) }))
vi.mock('../../queries/pagesSites', () => ({
  usePagesSites: () => ({
    isPending: false,
    isError: false,
    data: [
      { name: 'blog', domains: ['notes.example.com'], size_bytes: 1 },
      { name: 'docs', domains: [], size_bytes: 1 },
    ],
  }),
  usePagesSiteDetail: () => ({ data: undefined }),
}))
vi.mock('../overview/useAppUrl', () => ({ useDomainUrl: () => () => null }))
vi.mock('./NewSiteDialog', () => ({ NewSiteDialog: () => null }))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: (p: { children: ReactNode }) => <div>{p.children}</div>,
}))

describe('PagesList', () => {
  it('filters sites by name or domain', async () => {
    render(<PagesList />)
    const user = userEvent.setup()
    const box = screen.getByRole('searchbox')
    await user.type(box, 'NOTES')
    expect(screen.getByText('blog')).toBeInTheDocument()
    expect(screen.queryByText('docs')).toBeNull()
    await user.type(box, 'zz')
    expect(screen.getByRole('status')).toHaveTextContent('list.noMatch')
  })
})
