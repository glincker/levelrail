export type PageFetcher = (query: { limit: number; offset: number; cursor?: string }) => Promise<unknown>;

/** A page plus the server's X-Next-Cursor, when the list is cursor paged. */
export class CursorPage {
  readonly body: unknown;
  readonly next: string | undefined;

  constructor(body: unknown, next: string | undefined) {
    this.body = body;
    this.next = next;
  }
}

export interface PaginateOptions {
  pageSize?: number;
  /** Stop after this many items. */
  maxItems?: number;
}

/** Finds the item array in a list response: a bare array or the first array property. */
export function extractItems(page: unknown): unknown[] {
  if (Array.isArray(page)) return page;
  if (page && typeof page === "object") {
    const obj = page as Record<string, unknown>;
    for (const key of ["items", "data", "results"]) {
      if (Array.isArray(obj[key])) return obj[key] as unknown[];
    }
    for (const v of Object.values(obj)) if (Array.isArray(v)) return v;
  }
  return [];
}

/** Follows next cursors, else walks limit/offset until a short or repeated page. Honors early exit from `for await`. */
export async function* paginate<T = unknown>(fetchPage: PageFetcher, pageSize: number, opts: PaginateOptions = {}): AsyncGenerator<T> {
  const size = Math.max(1, opts.pageSize ?? pageSize);
  let offset = 0;
  let yielded = 0;
  let cursor: string | undefined;
  let previous: string | undefined;
  for (;;) {
    const res = await fetchPage(cursor === undefined ? { limit: size, offset } : { limit: size, offset, cursor });
    const next = res instanceof CursorPage ? res.next : undefined;
    const items = extractItems(res instanceof CursorPage ? res.body : res);
    // A route that ignores offset would otherwise repeat its first page forever.
    const signature = cursor === undefined && !next ? JSON.stringify(items) : undefined;
    if (signature !== undefined && signature === previous) return;
    previous = signature;
    for (const item of items) {
      if (opts.maxItems !== undefined && yielded >= opts.maxItems) return;
      yielded++;
      yield item as T;
    }
    if (next) {
      if (next === cursor) return;
      cursor = next;
    } else if (cursor !== undefined || items.length < size) {
      return;
    }
    offset += items.length;
  }
}

export async function collect<T>(iter: AsyncIterable<T>): Promise<T[]> {
  const out: T[] = [];
  for await (const v of iter) out.push(v);
  return out;
}
