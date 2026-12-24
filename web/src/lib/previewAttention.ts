import type { PreviewEnvironment } from '../types/previewEnvironment'

export interface PreviewAttention {
  // Carries the commit, so a new push is unread again.
  id: string
  kind: 'approval' | 'failed'
  preview: PreviewEnvironment
  href: string
}

export function previewsNeedingYou(
  previews: PreviewEnvironment[],
): PreviewAttention[] {
  return previews.flatMap((p) => {
    const failed = p.status === 'failed' || p.state === 'removal_failed'
    if (p.status !== 'awaiting_approval' && !failed) return []
    const kind = failed ? 'failed' : 'approval'
    return [
      {
        id: `preview:${kind}:${p.preview_app_id}:${p.head_sha}`,
        kind,
        preview: p,
        href: `/apps/${p.app_name}/previews`,
      },
    ]
  })
}

// ref: 02002d005369
