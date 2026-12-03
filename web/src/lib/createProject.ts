import { getProjectScope, setProjectScope } from './projectScope'

const STORE_NAME = 'project.viewed.v1'

export function rememberViewedProject(id: string): void {
  try {
    window.sessionStorage.setItem(STORE_NAME, id)
  } catch {
    // Blocked storage only loses the prefill.
  }
}

export function forgetViewedProject(id: string): void {
  try {
    if (window.sessionStorage.getItem(STORE_NAME) === id) {
      window.sessionStorage.removeItem(STORE_NAME)
    }
  } catch {
    // Nothing stored means nothing to forget.
  }
}

// The scope picker is explicit so it wins over the last viewed project.
export function defaultCreateProject(): string {
  const scoped = getProjectScope()
  if (scoped) return scoped
  try {
    return window.sessionStorage.getItem(STORE_NAME) ?? ''
  } catch {
    return ''
  }
}

// Creating from a project page must not be overridden by another scope.
export function startCreateInProject(id: string): void {
  rememberViewedProject(id)
  if (getProjectScope() !== '') setProjectScope(id)
}

// ref: b553ccde15ca
