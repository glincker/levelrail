// Own file so the shell can use the keys without the per-app preview queries.
export const previewEnvironmentKeys = {
  all: ['preview-environments'] as const,
  list: (appName: string) =>
    [...previewEnvironmentKeys.all, 'list', appName] as const,
}

// ref: 046ab386e873
