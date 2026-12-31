import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { hasKindIcon, KIND_ICON_KINDS } from '../../lib/attentionKindIcon'
import { AttentionKindIcon } from './AttentionKindIcon'

describe('AttentionKindIcon', () => {
  it('has an icon for the backup, archive and standby kinds', () => {
    for (const kind of [
      'standby_unhealthy',
      'log_archive_failing',
      'backup_external_failing',
    ]) {
      expect(hasKindIcon(kind)).toBe(true)
    }
  })

  it('renders every listed kind', () => {
    for (const kind of KIND_ICON_KINDS) {
      const { container, unmount } = render(
        <AttentionKindIcon kind={kind} className="size-4" />,
      )
      expect(container.querySelector('svg')).not.toBeNull()
      unmount()
    }
  })
})
