import { useEffect, useState } from 'react';
import { get } from '../api/client';

interface ResourceState<T> {
  path: string | null;
  requestKey?: string;
  data?: T;
  lastData?: T;
  error?: unknown;
  loading: boolean;
}

export function useResource<T>(path: string | null, load: (path: string, signal: AbortSignal) => Promise<T> = get, requestKey?: string) {
  const [state, setState] = useState<ResourceState<T>>({ path, requestKey, loading: Boolean(path) });
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    if (!path) return;
    const controller = new AbortController();
    setState((current) => ({ path, requestKey, loading: true,
      data: current.path === path && current.requestKey === requestKey ? current.data : undefined,
      lastData: current.path === path ? current.data ?? current.lastData : undefined }));
    load(path, controller.signal).then(
      (data) => { if (!controller.signal.aborted) setState({ path, requestKey, data, loading: false }); },
      (error: unknown) => { if (!controller.signal.aborted) setState({ path, requestKey, error, loading: false }); },
    );
    return () => controller.abort();
  }, [path, requestKey, revision, load]);

  return {
    ...(state.path === path && state.requestKey === requestKey
      ? state : { path, loading: Boolean(path), data: undefined, error: undefined }),
    lastData: state.path === path ? state.data ?? state.lastData : undefined,
    reload: () => setRevision((value) => value + 1),
  };
}
