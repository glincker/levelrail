import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { ApprovePreviewDialog } from './ApprovePreviewDialog'
import type { PreviewEnvironment } from '../types/previewEnvironment'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

function preview(headSha: string): PreviewEnvironment {
  return { pr_number: 7, head_sha: headSha } as PreviewEnvironment
}

// The button stands in for the refetch that follows an author's push.
function Harness() {
  const [sha, setSha] = useState('aaa111')
  return (
    <>
      <button type="button" onClick={() => setSha('bbb222')}>
        push
      </button>
      <ApprovePreviewDialog appName="web" preview={preview(sha)} />
    </>
  )
}

describe('ApprovePreviewDialog', () => {
  it('reopens with secrets unticked and the new commit', async () => {
    const user = userEvent.setup()
    renderWithQueryI18n(<Harness />)
    const openDialog = () =>
      user.click(screen.getByRole('button', { name: /approve/i }))

    await openDialog()
    await user.click(await screen.findByRole('checkbox'))
    await user.click(screen.getByRole('button', { name: /cancel/i }))
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    await user.click(screen.getByRole('button', { name: 'push' }))
    await openDialog()

    expect(await screen.findByRole('checkbox')).not.toBeChecked()
    expect(screen.getByText('bbb222')).toBeInTheDocument()
  })
})
