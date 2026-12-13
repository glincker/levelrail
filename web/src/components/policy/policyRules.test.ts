import { describe, expect, it } from 'vitest'
import en from '../../locales/en/deployPolicies.json'
import { POLICY_RULE_IDS } from '../../queries/deployPolicies'
import { rulesFromInputs } from './policyRules'

const NEW_RULES = [
  'forbid_latest_tag',
  'require_image_digest',
  'require_resource_limits',
  'require_image_signature',
  'require_recent_backup',
  'require_proven_restore',
] as const

describe('image and limit policy rules', () => {
  it.each(NEW_RULES)('lists %s with a title and hint', (id) => {
    expect(POLICY_RULE_IDS).toContain(id)
    const rule = (
      en.rules as Record<string, { title?: string; hint?: string }>
    )[id]
    expect(rule?.title).toBeTruthy()
    expect(rule?.hint).toBeTruthy()
  })

  it('sends nothing while the new rules are off', () => {
    expect(rulesFromInputs({}, {})).toEqual({ rules: {} })
  })

  it('sends the mode only, with no value, when a new rule is on', () => {
    expect(
      rulesFromInputs(
        {
          forbid_latest_tag: 'warn',
          require_resource_limits: 'enforce',
          require_image_signature: 'enforce',
        },
        {},
      ),
    ).toEqual({
      rules: {
        forbid_latest_tag: { mode: 'warn' },
        require_resource_limits: { mode: 'enforce' },
        require_image_signature: { mode: 'enforce' },
      },
    })
  })
})

describe('require_recent_backup limit', () => {
  it('sends no limit when the hours are empty and rejects a bad value', () => {
    const modes = { require_recent_backup: 'enforce' } as const
    expect(rulesFromInputs(modes, {})).toEqual({
      rules: { require_recent_backup: { mode: 'enforce' } },
    })
    expect(rulesFromInputs(modes, { require_recent_backup: '12' })).toEqual({
      rules: { require_recent_backup: { mode: 'enforce', limit: 12 } },
    })
    expect(rulesFromInputs(modes, { require_recent_backup: '-1' })).toEqual({
      badRule: 'require_recent_backup',
    })
  })
})
