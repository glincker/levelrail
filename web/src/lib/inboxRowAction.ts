import type { InboxEntry } from './inboxEntries'

export type InboxRowActionPlan =
  | { type: 'redeploy'; app: string; image: string; rollback: boolean }
  | { type: 'link'; to: string; label: 'fix' | 'review' }
  | { type: 'dismiss' }

// One inline button per row. Sign-ins keep their own number match controls.
export function inboxRowAction(e: InboxEntry): InboxRowActionPlan | null {
  if (e.archived) return null
  const a = e.action
  if (a?.type === 'signIn') return null
  if (a?.type === 'deployApproval') {
    return { type: 'link', to: e.href, label: 'review' }
  }
  if (a?.type === 'retryDeploy') {
    const rollback = !!a.lastGoodImage && a.lastGoodImage !== a.image
    return {
      type: 'redeploy',
      app: a.app,
      image: rollback && a.lastGoodImage ? a.lastGoodImage : a.image,
      rollback,
    }
  }
  if (e.resolved) return { type: 'dismiss' }
  return { type: 'link', to: a?.type === 'link' ? a.to : e.href, label: 'fix' }
}

// ref: d84312f6b5d5
