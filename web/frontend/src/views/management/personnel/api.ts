import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, get, mutation, post, request, workbenchChangedEvent, write } from '../../../api/client';
import type { CursorPage, Result } from '../../../api/management';
import type { PersonnelScope } from '../../../hooks/usePersonnelWorkspace';
import { useCursorResource } from '../../../hooks/useCursorPage';
import { useResource } from '../../../hooks/useResource';

export type PersonnelView = 'self' | 'people' | 'history' | 'export' | 'positions' | 'candidates' | 'grants' | 'tasks' | 'requests' | 'files' | 'audit' | 'grant_history' | 'registrations' | 'sharing_orgs' | 'sharing_detail' | 'sharing_tree' | 'draft_files';

export function queryPersonnel<T>(scope: PersonnelScope | undefined, view: PersonnelView, data: object = {}) {
  return post<T>('/personnel/query', { ...scope, view, ...data });
}

export function usePersonnelQuery<T>(scope: PersonnelScope | undefined, view: PersonnelView, data: object = {}, enabled = true, refresh = 0) {
  const encoded = JSON.stringify({ ...scope, view, ...data });
  const load = useCallback((_path: string, signal: AbortSignal) =>
    write<T>('POST', '/personnel/query', JSON.parse(encoded), crypto.randomUUID(), signal), [encoded]);
  const query = useResource<T>(enabled ? '/personnel/query' : null, load, encoded);
  const previousRefresh = useRef(refresh);
  useEffect(() => {
    if (previousRefresh.current !== refresh) {
      previousRefresh.current = refresh;
      query.reload();
    }
  }, [refresh, query.reload]);
  return query;
}

function loadPersonnelPage<T>(encoded: string, signal: AbortSignal) {
  return write<CursorPage<T>>('POST', '/personnel/query', JSON.parse(encoded), crypto.randomUUID(), signal);
}

export function usePersonnelPage<T>(scope: PersonnelScope, view: 'people' | 'tasks' | 'requests' | 'grant_history' | 'audit' | 'registrations' | 'sharing_orgs' | 'draft_files', filters: object, enabled: boolean, refresh: number, revision = 0) {
  const key = JSON.stringify({ ...scope, view, ...filters });
  const request = useCallback((cursor: string) => JSON.stringify({ ...JSON.parse(key), cursor }), [key]);
  return useCursorResource<T>(JSON.stringify([key, revision]), request, loadPersonnelPage<T>, { enabled, refresh, revision });
}

export function permissionLost(error: unknown) {
  return error instanceof ApiError && (error.status === 401 || error.status === 403);
}

function uncertain(error: unknown) {
  return !(error instanceof ApiError) || error.status >= 500;
}

type InputMessage = 'people.invalidDates' | 'draft.invalidRange' | 'draft.invalidTime' | 'draft.incomplete'
  | 'files.limit' | 'files.contractRequires' | 'files.removeFirst' | 'grants.invalidAccount' | 'grants.invalidScope'
  | 'grants.invalidLimit' | 'confirmation.missingPolicy' | 'operation.invalidInput';

export class PersonnelInputError extends Error {
  constructor(readonly messageKey: InputMessage) {
    super(messageKey);
  }
}

interface UploadReceipt {
  key: string;
  id?: string;
}

// A write with an unconfirmed outcome can be retried only with its original
// payload/key. The receipt is checked before replay, including file uploads.
export function usePersonnelActions(onPermissionLost: (error: unknown) => void) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [receipt, setReceipt] = useState<Result>();
  const [retryTask, setRetryTask] = useState<(() => Promise<void>)>();
  const running = useRef(false);
  const pendingKeys = useRef(new Map<string, string>());
  const uploadKeys = useRef(new WeakMap<File, Map<string, UploadReceipt>>());
  const unknownWrite = useRef(false);

  async function send(key: string, retrying: boolean, writeRequest: () => Promise<Result>) {
    try {
      if (retrying) {
        try {
          return await get<Result>('/management/operations/by-key/' + key);
        } catch (error) {
          if (!(error instanceof ApiError) || error.status !== 404) throw error;
        }
      }
      return await writeRequest();
    } catch (error) {
      if (uncertain(error) && !(error instanceof PersonnelInputError)) unknownWrite.current = true;
      throw error;
    }
  }

  async function change(action: string, body: object, publish = true) {
    const identity = action + JSON.stringify(body);
    const previousKey = pendingKeys.current.get(identity);
    const key = previousKey ?? crypto.randomUUID();
    pendingKeys.current.set(identity, key);
    try {
      let sent = false;
      const result = await send(key, Boolean(previousKey), () => {
        sent = true;
        return post<Result>('/personnel/' + action, body, key);
      });
      pendingKeys.current.delete(identity);
      if (publish) {
        setReceipt(result);
        // The client broadcasts successful personnel writes. A recovered
        // receipt does not replay the write and must notify listeners here.
        if (!sent && ['grants', 'submit', 'decide'].includes(action)) window.dispatchEvent(new Event(workbenchChangedEvent));
      }
      return result;
    } catch (error) {
      if (!unknownWrite.current) pendingKeys.current.delete(identity);
      throw error;
    }
  }

  async function upload(file: File, meta: object) {
    if (!file.size || file.size > 10 * 1024 * 1024 || !/\.(pdf|jpg|jpeg|png|docx)$/i.test(file.name)) throw new PersonnelInputError('files.limit');
    const encoded = btoa(String.fromCharCode(...new TextEncoder().encode(JSON.stringify({ ...meta, name: file.name }))))
      .replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '');
    const keys = uploadKeys.current.get(file) ?? new Map<string, UploadReceipt>();
    const previous = keys.get(encoded);
    const entry = previous ?? { key: crypto.randomUUID() };
    if (entry.id) return entry.id;
    keys.set(encoded, entry);
    uploadKeys.current.set(file, keys);
    try {
      const result = await send(entry.key, Boolean(previous), () =>
        mutation<Result>('/personnel/files/upload', 'POST', entry.key, file, {
          'X-File-Metadata': encoded, 'Content-Type': 'application/octet-stream',
        }));
      entry.id = result.id;
      return result.id;
    } catch (error) {
      if (!unknownWrite.current) keys.delete(encoded);
      throw error;
    }
  }

  async function run(task: () => Promise<void>) {
    if (running.current) return;
    running.current = true;
    unknownWrite.current = false;
    setBusy(true);
    setError(undefined);
    setRetryTask(undefined);
    try {
      await task();
    } catch (failure) {
      if (permissionLost(failure)) onPermissionLost(failure);
      else {
        setError(failure);
        if (unknownWrite.current) setRetryTask(() => task);
      }
    } finally {
      running.current = false;
      setBusy(false);
    }
  }

  return {
    busy, error, receipt, uncertain: retryTask !== undefined,
    clearError: () => setError(undefined), clearReceipt: () => setReceipt(undefined),
    retry: retryTask ? () => void run(retryTask) : undefined,
    run, change, upload,
  };
}

export type PersonnelActions = ReturnType<typeof usePersonnelActions>;

export function useScopeError(error: unknown, onPermissionLost: (error: unknown) => void) {
  useEffect(() => {
    if (permissionLost(error)) onPermissionLost(error);
  }, [error, onPermissionLost]);
}

export function download(blob: Blob, name: string) {
  const link = document.createElement('a');
  link.href = URL.createObjectURL(blob);
  link.download = name;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}

export async function downloadPersonnelFile(scope: PersonnelScope, requestId: string, fileId: string, name: string) {
  const csrf = document.cookie.match(/(?:^|;\s*)(?:__Host-)?open_auth_csrf=([^;]*)/)?.[1] ?? '';
  const response = await request('/v1/personnel/files/download', {
    method: 'POST', body: JSON.stringify({ ...scope, request_id: requestId, file_id: fileId }),
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
  });
  download(await response.blob(), name);
}
