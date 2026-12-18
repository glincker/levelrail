import { describe, expect, it } from 'vitest'
import { nodeFromSearch } from './resourceSheetTabs'
import { canvasSelection } from '../../lib/viewContext'

describe('group focus never opens the inspector or sheet', () => {
  it('drops group nodes from the sheet and the selection', () => {
    expect(nodeFromSearch('group:g1')).toBeUndefined()
    expect(canvasSelection({ node: 'group:g1' })).toBeUndefined()
    expect(nodeFromSearch('app:web')).toEqual({ kind: 'app', name: 'web' })
  })
})
