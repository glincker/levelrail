import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { DeploySpecForm } from './DeploySpecForm'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
  }: {
    children: ReactNode
    params: { name: string }
  }) => <a href={`/apps/${params.name}/deploys`}>{children}</a>,
}))
vi.mock('../queries/appGroup', () => ({
  useDeploySpec: () => ({
    mutate: vi.fn(),
    isPending: false,
    isError: false,
    isSuccess: true,
    data: {
      app_id: 'app_1',
      all_succeeded: false,
      services: [
        { service_key: 'api', service_name: 'shop-api', image: 'img' },
        { service_key: 'job', service_name: 'shop-job', error: 'boom' },
      ],
    },
  }),
}))

describe('DeploySpecForm result', () => {
  it('links started services and keeps the error for failed ones', () => {
    render(<DeploySpecForm appName="shop" />)
    expect(screen.getByRole('link', { name: 'api' })).toHaveAttribute(
      'href',
      '/apps/shop-api/deploys',
    )
    expect(screen.getByText('specResult.started')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'job' })).not.toBeInTheDocument()
    expect(screen.getByText('boom')).toBeInTheDocument()
  })
})
