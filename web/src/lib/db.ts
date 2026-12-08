const database = new Promise<IDBDatabase>((resolve, reject) => {
  const req = indexedDB.open('aether-transfer-v1', 1)
  req.onupgradeneeded = () => {
    for (const id of ['jobs', 'sources', 'parts'])
      req.result.createObjectStore(id)
  }
  req.onsuccess = () => resolve(req.result)
  req.onerror = () => reject(req.error)
})
type Store = 'jobs' | 'sources' | 'parts'
async function run<T>(
  name: Store,
  mode: IDBTransactionMode,
  op: (os: IDBObjectStore) => IDBRequest<T>,
) {
  const db = await database
  return new Promise<T>((resolve, reject) => {
    const tx = db.transaction(name, mode)
    const req = op(tx.objectStore(name))
    tx.oncomplete = () => resolve(req.result)
    tx.onabort = tx.onerror = () => reject(tx.error || req.error)
  })
}
export const db = {
  all: <T>(s: Store) => run<T[]>(s, 'readonly', (os) => os.getAll()),
  get: <T>(s: Store, k: string) => run<T>(s, 'readonly', (os) => os.get(k)),
  put: (s: Store, k: string, v: unknown) =>
    run(s, 'readwrite', (os) => os.put(v, k)),
  del: (s: Store, k: string | IDBKeyRange) =>
    run(s, 'readwrite', (os) => os.delete(k)),
}
