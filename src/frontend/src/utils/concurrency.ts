/**
 * Runs an async worker over items with bounded concurrency and optional AbortSignal.
 */
export async function mapWithConcurrency<T, R>(
  items: T[],
  concurrency: number,
  worker: (item: T) => Promise<R>,
  signal?: AbortSignal,
): Promise<R[]> {
  if (items.length === 0) return [];
  const results: R[] = new Array(items.length);
  let nextIdx = 0;
  const count = Math.max(1, Math.min(concurrency, items.length));

  await Promise.all(
    Array.from({ length: count }, async () => {
      while (true) {
        if (signal?.aborted) {
          throw new DOMException('Aborted', 'AbortError');
        }
        const idx = nextIdx++;
        if (idx >= items.length) return;
        results[idx] = await worker(items[idx]);
      }
    }),
  );

  return results;
}
