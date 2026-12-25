import type { BackupRecipe } from '../../types/backupProtection'

export interface PolicyDraft {
  excludes: string[]
  preHook: string
  postHook: string
  pause: boolean
}

/** Adds a recipe to unsaved policy fields. Hooks already typed stay as a pair, as on the server. */
export function withRecipe(
  draft: PolicyDraft,
  recipe: BackupRecipe,
): PolicyDraft {
  const paths = (recipe.excludes ?? []).map((e) => e.path)
  const ownHooks = draft.preHook.trim() !== '' || draft.postHook.trim() !== ''
  return {
    excludes: [...new Set([...draft.excludes, ...paths])],
    preHook: ownHooks ? draft.preHook : (recipe.pre_hook ?? ''),
    postHook: ownHooks ? draft.postHook : (recipe.post_hook ?? ''),
    pause: draft.pause || recipe.pause,
  }
}

// ref: 8fd0f8f200ce
