import { imageTag } from './deploymentPresentation'

export function releaseLabel(release: {
  image: string
  commit_sha?: string
}): string {
  return release.commit_sha
    ? release.commit_sha.slice(0, 7)
    : imageTag(release.image)
}

// ref: 14b51ea90bca
