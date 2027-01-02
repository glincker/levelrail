import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import {
  clearSessionEndReason,
  sessionEndReason,
  watchSessionEnd,
} from '../../lib/sessionEndReason'
import { SessionEndedNotice } from './SessionEndedNotice'
import '@/test/allI18n'

async function refuse(code: string) {
  const watched = watchSessionEnd(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'x', code }), { status: 401 }),
    ),
  )
  return watched('/api/v1/shell')
}

afterEach(clearSessionEndReason)

describe('why the session ended', () => {
  it.each([
    ['session_idle_timeout', /not used/],
    ['session_max_lifetime', /maximum time/],
    ['session_evicted', /too many/],
    ['session_rebind_required', /browser or network changed/],
    ['constructor', /upgrade or restart/],
  ])('%s has its own text', async (code, text) => {
    const res = await refuse(code)
    render(<SessionEndedNotice reason={sessionEndReason()} />)
    expect(screen.getByRole('status')).toHaveTextContent(text)
    await expect(res.json()).resolves.toMatchObject({ code })
  })
})
