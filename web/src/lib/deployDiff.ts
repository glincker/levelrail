import type {
  DeployCompare,
  DeployCompareEnvChange,
  DeployCompareField,
} from '../types/deployCompare'

// Fields that describe which build ran; everything else is runtime config.
const IMAGE_FIELDS = ['image', 'image_digest', 'commit_sha', 'source']

export interface DeployDiff {
  image: DeployCompareField[]
  config: DeployCompareField[]
  env: DeployCompareEnvChange[]
  total: number
}

/** deployDiff splits one compare payload into the image, config and env groups the single diff view shows. */
export function deployDiff(compare: DeployCompare): DeployDiff {
  const changes = compare.changes ?? []
  const image = changes.filter((c) => IMAGE_FIELDS.includes(c.field))
  const config = changes.filter((c) => !IMAGE_FIELDS.includes(c.field))
  const env = compare.env_changes ?? []
  return {
    image,
    config,
    env,
    total: image.length + config.length + env.length,
  }
}

/** envValueVisible is true only for literal keys; secret, database and vault values are never rendered. */
export function envValueVisible(change: DeployCompareEnvChange): boolean {
  return change.kind === 'literal'
}
