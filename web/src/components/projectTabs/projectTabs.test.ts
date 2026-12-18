import { describe, expect, it } from 'vitest'
import { pickPanelApp, projectPanelTab } from './projectTabs'

describe('projectPanelTab', () => {
  it('maps the three panel tabs and leaves everything else on the map', () => {
    expect(projectPanelTab('logs')).toBe('logs')
    expect(projectPanelTab('observability')).toBe('observability')
    expect(projectPanelTab('settings')).toBe('settings')
    expect(projectPanelTab('architecture')).toBeNull()
    expect(projectPanelTab('deployments')).toBeNull()
    expect(projectPanelTab(undefined)).toBeNull()
  })
})

describe('pickPanelApp', () => {
  it('keeps a valid pick, else the first app, else empty', () => {
    expect(pickPanelApp(['a', 'b'], 'b')).toBe('b')
    expect(pickPanelApp(['a', 'b'], 'gone')).toBe('a')
    expect(pickPanelApp([], 'x')).toBe('')
  })
})
