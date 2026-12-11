import { useEffect, useRef, useState } from 'react';
import LaunchRounded from '@mui/icons-material/LaunchRounded';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import { useTranslation } from 'react-i18next';
import { ApiError, write } from '../../api/client';
import { Failure } from '../../components/common/Feedback';
import { useSession } from '../../router/session';
import { recordApplicationLaunch } from './personalPreferences';

export default function ApplicationLaunchButton({ id, name, refresh }: { id: string; name: string; refresh: () => void }) {
  const { t } = useTranslation(['management', 'common']);
  const { me } = useSession();
  const active = useRef<AbortController | null>(null);
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const eligibilityChanged = error instanceof ApiError && [403, 404].includes(error.status);
  const action = busy ? t('common:feedback.processing') : error ? t('workspace.retryLaunch') : t('applications.quickLogin');

  useEffect(() => {
    const restore = (event: PageTransitionEvent) => {
      if (event.persisted) setBusy(false);
    };
    window.addEventListener('pageshow', restore);
    return () => window.removeEventListener('pageshow', restore);
  }, []);
  useEffect(() => () => active.current?.abort(), []);

  async function launch() {
    if (active.current) return;
    const request = new AbortController();
    active.current = request;
    setBusy(true);
    setError(undefined);
    try {
      const response = await write<{ launch_url: string }>('POST', '/management/me/applications/' + id + '/launch', {}, crypto.randomUUID(), request.signal);
      if (request.signal.aborted) return;
      recordApplicationLaunch(me.id, id);
      window.location.assign(response.launch_url);
    } catch (failure) {
      if (!request.signal.aborted) {
        setError(failure);
        setBusy(false);
      }
    } finally {
      active.current = null;
    }
  }

  return <Stack sx={{ alignItems: 'flex-start', minWidth: 0 }} spacing={1}>
    {error !== undefined && <Failure error={error} />}
    {eligibilityChanged ? (
      <Button variant="outlined" onClick={() => { refresh(); setError(undefined); }}>{t('workspace.refreshEligibility')}</Button>
    ) : (
      <Button variant="contained" endIcon={<LaunchRounded />} disabled={busy} onClick={() => void launch()}
        aria-description={name}>{action}</Button>
    )}
  </Stack>;
}
