import type {
  PasswordCopies,
  PasswordCopyChoice,
  PasswordCopyRef,
} from '../../../queries/databasePasswordRotation'

export const copyId = (c: PasswordCopyRef) => `${c.app}\n${c.key}`

/** Gives every copy of the plan one answer: linked when it can be and was not unticked, else left. */
export function copyChoice(
  plan: PasswordCopies,
  unlinked: ReadonlySet<string>,
): PasswordCopyChoice {
  const link: PasswordCopyRef[] = []
  const keep: PasswordCopyRef[] = []
  for (const c of plan.copies ?? []) {
    const target = c.reason || unlinked.has(copyId(c)) ? keep : link
    target.push({ app: c.app, key: c.key })
  }
  return { plan_hash: plan.plan_hash, link, keep }
}

// ref: f2bdf28bc95d
