import { createRef } from 'react'
import { render, screen, fireEvent } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Deployment } from '../../types/deployment'
import { DeploymentList } from './DeploymentList'
import { AllI18n } from '@/test/allI18n'

const row = {
  id: 'dep_1',
  app: 'web',
  status: 'succeeded',
  image: 'web:1',
  started_at: '2026-01-01T00:00:00Z',
  preview_image_url: null,
} as unknown as Deployment

describe('DeploymentList note action', () => {
  it('opens the details instead of the logs', () => {
    const onNote = vi.fn()
    const onOpen = vi.fn()
    render(
      <AllI18n>
        <DeploymentList
          rows={[row]}
          now={Date.now()}
          openId=""
          focusId=""
          onOpen={onOpen}
          onNote={onNote}
          scrollRef={createRef<HTMLDivElement>()}
        />
      </AllI18n>,
    )
    const [button] = screen.getAllByRole('button', { name: 'Add note' })
    if (!button) throw new Error('no note button')
    fireEvent.click(button)
    expect(onNote).toHaveBeenCalledWith('dep_1')
    expect(onOpen).not.toHaveBeenCalled()
  })
})
