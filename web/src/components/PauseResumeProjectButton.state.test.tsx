import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { PauseResumeProjectButton } from './PauseResumeProjectButton'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

function renderButton(running: boolean) {
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <PauseResumeProjectButton id="proj_1" name="demo" running={running} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('PauseResumeProjectButton state', () => {
  it('shows only Stop while running', () => {
    renderButton(true)
    expect(screen.getByRole('button', { name: /stop project/i })).toBeVisible()
    expect(screen.queryByRole('button', { name: /start project/i })).toBeNull()
  })

  it('shows only Start when stopped', () => {
    renderButton(false)
    expect(screen.getByRole('button', { name: /start project/i })).toBeVisible()
    expect(screen.queryByRole('button', { name: /stop project/i })).toBeNull()
  })
})
