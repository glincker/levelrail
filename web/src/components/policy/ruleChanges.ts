import { POLICY_RULE_IDS, type PolicyRules } from '../../queries/deployPolicies'

export const PRESETS_ID = 'policy-presets'

/** Which rules differ, so replacing a draft can say so first. */
export function ruleChanges(current: PolicyRules, next: PolicyRules) {
  return POLICY_RULE_IDS.flatMap((id) => {
    const a = current[id]
    const b = next[id]
    const from = a?.mode ?? 'off'
    const to = b?.mode ?? 'off'
    const sameValue =
      a?.limit === b?.limit &&
      (a?.values ?? []).join() === (b?.values ?? []).join()
    if (from === to && (from === 'off' || sameValue)) return []
    return [{ id, from, to }]
  })
}

// ref: ebebb341e883
