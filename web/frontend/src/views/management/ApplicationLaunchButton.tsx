import { useEffect, useRef, useState } from 'react';
import Link from '@mui/material/Link';
import Dialog from '@mui/material/Dialog';
import DialogTitle from '@mui/material/DialogTitle';
import DialogContent from '@mui/material/DialogContent';
import DialogActions from '@mui/material/DialogActions';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import { useTranslation } from 'react-i18next';
import type { PersonalApplication } from '../../api/management';
import { ApiError, write } from '../../api/client';
import { Failure } from '../../components/common/Feedback';
import { useSession } from '../../router/session';
import { recordApplicationLaunch } from './personalPreferences';

export default function ApplicationLaunchButton({ app, compact, refresh }: { app: PersonalApplication; compact: boolean; refresh: () => void }) {
  const { id, name, entry_url: entry } = app;
  const quick = app.available && app.quick_login;
  const { t } = useTranslation(['management', 'common']);
  const { me } = useSession();
  const active = useRef<AbortController | null>(null);
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const eligibilityChanged = error instanceof ApiError && [403, 404].includes(error.status);
  const action = busy ? t('common:feedback.processing') : error ? t('workspace.retryLaunch') : quick ? t('applications.quickLogin') : undefined;

  useEffect(() => () => active.current?.abort(), []);

  async function launch() {
    if (active.current) return;
    // Open synchronously while the click still grants a user activation.
    const tab = window.open('about:blank', '_blank');
    if (tab) tab.opener = null;
    const request = new AbortController();
    request.signal.addEventListener('abort', () => tab?.close(), { once: true });
    active.current = request;
    setBusy(true);
    setError(undefined);
    try {
      const response = await write<{ launch_url: string }>('POST', '/management/me/applications/' + id + '/launch', {}, crypto.randomUUID(), request.signal);
      if (request.signal.aborted) return;
      recordApplicationLaunch(me.id, id);
      if (!tab) window.location.assign(response.launch_url);
      else if (!tab.closed) tab.location.replace(response.launch_url);
    } catch (failure) {
      tab?.close();
      if (!request.signal.aborted) {
        setError(failure);
      }
    } finally {
      active.current = null;
      if (!request.signal.aborted) setBusy(false);
    }
  }

  return <Stack sx={{ minWidth: 0 }} spacing={1}>
    <h2 style={{ margin: 0, display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)' }}><Link component="a" variant={compact ? 'body2' : 'h6'} href={entry} target="_blank" rel="noopener noreferrer" noWrap
      aria-description={action} aria-disabled={busy || undefined} underline="none"
      sx={{ maxWidth: '100%', fontWeight: 600, '&::before': { content: 'none' },
        '&:hover': { textDecoration: 'none' }, color: 'light-dark(#1565c0, #90caf9)', '&:focus-visible': { outline: '2px solid', outlineOffset: 2 } }}
      onClick={event => {
        if (!quick) return;
        event.preventDefault();
        if (!eligibilityChanged) void launch();
        else { refresh(); setError(undefined); }
      }}>{name}</Link></h2>
    {error !== undefined && <Dialog open onClose={() => setError(undefined)} aria-labelledby="launch-error">
      <DialogTitle id="launch-error">{name}</DialogTitle>
      <DialogContent><Failure error={error} /></DialogContent>
      <DialogActions>
        <Button onClick={() => setError(undefined)}>{t('common:actions.close')}</Button>
        {eligibilityChanged
          ? <Button onClick={() => { refresh(); setError(undefined); }}>{t('workspace.refreshEligibility')}</Button>
          : <Button disabled={busy} onClick={() => void launch()}>{t('workspace.retryLaunch')}</Button>}
      </DialogActions>
    </Dialog>}
  </Stack>;
}
