// The one IndexedDB record behind the query cache. Every call may reject
// (private mode, quota, blocked storage); the caller swallows it.

export interface SnapshotStore {
  read: () => Promise<string | null>
  write: (value: string) => Promise<void>
  clear: () => Promise<void>
}

const DB_NAME = 'app-query-cache'
const TABLE = 'snapshot'
const KEY = 'current'

function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1)
    req.onupgradeneeded = () => {
      req.result.createObjectStore(TABLE)
    }
    req.onsuccess = () => {
      resolve(req.result)
    }
    req.onerror = () => {
      reject(req.error ?? new Error('open failed'))
    }
  })
}

async function run(
  mode: IDBTransactionMode,
  op: (table: IDBObjectStore) => IDBRequest,
): Promise<unknown> {
  const db = await open()
  try {
    return await new Promise<unknown>((resolve, reject) => {
      const tx = db.transaction(TABLE, mode)
      const req = op(tx.objectStore(TABLE))
      tx.oncomplete = () => {
        resolve(req.result)
      }
      tx.onerror = tx.onabort = () => {
        reject(tx.error ?? new Error('transaction failed'))
      }
    })
  } finally {
    db.close()
  }
}

export const idbSnapshotStore: SnapshotStore = {
  read: async () => {
    const value = await run('readonly', (t) => t.get(KEY))
    return typeof value === 'string' ? value : null
  },
  write: async (value) => {
    await run('readwrite', (t) => t.put(value, KEY))
  },
  clear: async () => {
    await run('readwrite', (t) => t.delete(KEY))
  },
}

// ref: 8c8651e5ef6b
