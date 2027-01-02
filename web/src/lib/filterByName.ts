// Case blind substring match on name; a blank term keeps every row.
export function filterByName<T extends { name: string }>(
  rows: T[],
  term: string,
): T[] {
  const q = term.trim().toLowerCase()
  return q ? rows.filter((row) => row.name.toLowerCase().includes(q)) : rows
}

// ref: 2f2d93baa8ec
