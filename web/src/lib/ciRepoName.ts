// Suggests a service name from a clone URL, so the add form starts filled in.
export function suggestRepoName(url: string): string {
  const last =
    url
      .trim()
      .replace(/\/+$/, '')
      .replace(/\.git$/, '')
      .split(/[/:]/)
      .pop() ?? ''
  return last
    .toLowerCase()
    .replace(/[^a-z0-9-]+/g, '-')
    .replace(/^-+|-+$/g, '')
}

// ref: b1eb88a9d931
