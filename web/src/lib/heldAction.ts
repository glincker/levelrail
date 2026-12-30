import i18n from 'i18next'
import { ApiError } from './apiError'

// A 202 that parked the action for a second person: nothing has changed yet.
export class HeldError extends ApiError {
  constructor() {
    super(202, i18n.t('common:held.message'))
    this.name = 'HeldError'
  }
}

export function isHeld(error: unknown): error is HeldError {
  return error instanceof HeldError
}

export function isHeldBody(status: number, body: unknown): boolean {
  if (status !== 202 || typeof body !== 'object' || body === null) return false
  return (
    ('status' in body && body.status === 'held') ||
    ('held' in body && body.held === true) ||
    ('pending_approval' in body && Boolean(body.pending_approval))
  )
}

export function throwIfHeld(status: number, body: unknown): void {
  if (isHeldBody(status, body)) throw new HeldError()
}

// ref: b0659bbfe239
