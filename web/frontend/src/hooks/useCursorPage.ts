import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { get } from '../api/client';
import type { CursorPage } from '../api/management';
import { useResource } from './useResource';

export const pageSizes = [5, 10, 25, 50, 100];
type Position = { cursor: string; offset: number };
const start: Position[] = [{ cursor: '', offset: 0 }];

function requestPath(path: string, cursor: string, limit?: number) {
  const params = new URLSearchParams({ cursor });
  if (limit) params.set('limit', String(limit));
  return path + (path.includes('?') ? '&' : '?') + params;
}

// Fixed-size endpoints return 50 rows. Smaller pages share a response, while
// a 100-row page is published only after both reads have succeeded.
export function useCursorPage<T>(path: string | null, mode: 'fixed' | 'limit' = 'fixed') {
  const [size, setSize] = useState(10);
  const [pages, setPages] = useState({ path, history: start });
  const history = pages.path === path ? pages.history : start;
  if (pages.path !== path) setPages({ path, history });
  const { cursor, offset } = history[history.length - 1];
  const url = path ? requestPath(path, cursor, mode === 'limit' ? size : undefined) : null;
  const combine = mode === 'fixed' && size === 100;
  const load = useCallback(async (url: string, signal: AbortSignal) => {
    const first = await get<CursorPage<T>>(url, signal);
    if (!combine || !path || !first.next_cursor) return first;
    const second = await get<CursorPage<T>>(requestPath(path, first.next_cursor), signal);
    return { data: first.data.concat(second.data), next_cursor: second.next_cursor };
  }, [combine, path]);
  const query = useResource(url, load, combine ? 'double' : 'single');
  const batch = query.data;
  // A refresh can remove the last local slice (e.g. messages marked read).
  if (batch && offset > 0 && offset >= batch.data.length) {
    setPages({ path, history: history.slice(0, -1) });
  }
  const data = useMemo(() => batch && ({ ...batch, data: batch.data.slice(offset, offset + size) }), [batch, offset, size]);
  const next = batch && offset + size < batch.data.length ? { cursor, offset: offset + size }
    : batch?.next_cursor ? { cursor: batch.next_cursor, offset: 0 } : undefined;
  // Compact lists scroll with the document. Restore their start only after a
  // navigation, never when a background refresh or detail return restores data.
  const listStart = useRef<HTMLElement>(null);
  const attachList = useCallback((node: HTMLElement | null) => { listStart.current = node; }, []);
  const pendingScroll = useRef(false);
  useLayoutEffect(() => {
    if (!pendingScroll.current || query.loading) return;
    pendingScroll.current = false;
    listStart.current?.scrollIntoView({ block: 'start' });
  }, [history, size, query.loading]);
  const go = (history: Position[]) => {
    pendingScroll.current = true;
    setPages({ path, history });
  };
  return {
    ...query, data, listStart: attachList,
    pageKey: JSON.stringify([path, size, history.length]),
    pageNumber: history.length, pageSize: size, count: data?.data.length ?? 0,
    changeSize: (value: number) => { setSize(value); go(start); },
    first: history.length > 1 ? () => go(start) : undefined,
    previous: history.length > 1 ? () => go(history.slice(0, -1)) : undefined,
    next: next ? () => go([...history, next]) : undefined,
  };
}
