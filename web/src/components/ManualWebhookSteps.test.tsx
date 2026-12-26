import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { ManualWebhookSteps } from './ManualWebhookSteps'

it('links to the repository webhook page only when the host is known', () => {
  const { rerender } = render(
    <AllI18n>
      <ManualWebhookSteps repoUrl="https://github.com/o/r.git" />
    </AllI18n>,
  )
  expect(screen.getByRole('link').getAttribute('href')).toBe(
    'https://github.com/o/r/settings/hooks',
  )
  rerender(
    <AllI18n>
      <ManualWebhookSteps repoUrl="https://git.example.com/o/r.git" />
    </AllI18n>,
  )
  expect(screen.queryByRole('link')).toBeNull()
  expect(screen.getByText(/application\/json/)).toBeTruthy()
})
