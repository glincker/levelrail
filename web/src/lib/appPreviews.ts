// foldPreviews leaves pull request previews out of a list unless they were asked for.
export function foldPreviews<T extends { preview_of?: unknown }>(
  apps: T[],
  show: boolean,
): { visible: T[]; previews: number } {
  const real = apps.filter((app) => !app.preview_of)
  return {
    visible: show ? apps : real,
    previews: apps.length - real.length,
  }
}

// ref: 108e12e47a6b
