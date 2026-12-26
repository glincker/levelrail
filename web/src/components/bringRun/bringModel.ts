import type { AdoptCandidate, AdoptChoice } from '../../queries/adoptDiscovery'

export interface BringGroup {
  // The candidate ID, which is what record-in-place accepts.
  id: string
  name: string
  // Set for a compose stack, null for a lone container.
  project: string | null
  candidate: AdoptCandidate
  choices: AdoptChoice[]
  defaultChoice: AdoptChoice
  adopted: boolean
}

const ALL: AdoptChoice[] = ['manage', 'watch', 'ignore']

function toGroup(candidate: AdoptCandidate): BringGroup {
  const choices =
    candidate.kind === 'unknown' ? ALL.filter((c) => c !== 'manage') : ALL
  const { suggestion } = candidate
  return {
    id: candidate.id,
    name: candidate.name,
    project: candidate.kind === 'compose_project' ? candidate.name : null,
    candidate,
    choices,
    // Watch changes nothing on the host, so it is the safe fallback.
    defaultChoice:
      suggestion && choices.includes(suggestion) ? suggestion : 'watch',
    adopted: candidate.adopted === true,
  }
}

/** bringGroups makes one group per compose project or lone container: stacks first, recorded ones last. */
export function bringGroups(
  candidates: readonly AdoptCandidate[],
): BringGroup[] {
  const rank = (g: BringGroup) => (g.adopted ? 2 : g.project ? 0 : 1)
  return candidates
    .map(toGroup)
    .sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name))
}

/** choiceFor is the user's pick when the group allows it, else the default. */
export function choiceFor(
  group: BringGroup,
  picks: Partial<Record<string, AdoptChoice>>,
): AdoptChoice {
  const pick = picks[group.id]
  return pick && group.choices.includes(pick) ? pick : group.defaultChoice
}

// ref: 0c32c86388ee
