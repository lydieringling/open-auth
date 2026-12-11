import { useEffect, useEffectEvent, useState } from 'react';
import StarRounded from '@mui/icons-material/StarRounded';
import StarBorderRounded from '@mui/icons-material/StarBorderRounded';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { PersonalApplication } from '../../api/management';
import { memberAuditPath, messagePath } from '../../api/messages';
import { Resource } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import Section from '../../components/common/Section';
import StatusChip from '../../components/common/StatusChip';
import Field from '../../components/forms/Field';
import { option } from '../../components/forms/managementFields';
import { useResource } from '../../hooks/useResource';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { useSession } from '../../router/session';
import ApplicationLaunchButton from './ApplicationLaunchButton';
import ApplicationLogo from './ApplicationLogo';
import { applicationPreferences, completeGuideStep, saveApplicationFavorites } from './personalPreferences';

export default function PersonalApplications() {
  const { t, i18n } = useTranslation(['navigation', 'management']);
  const { me } = useSession();
  const restricted = me.kind === 'cross_base';
  const query = useResource<PersonalApplication[]>('/management/me/applications');
  const [preferences, setPreferences] = useState(() => applicationPreferences(me.id));
  const [base, setBase] = useState('');
  const [search, setSearch] = useState('');
  const [sort, setSort] = useState('name');
  const [favoritesOnly, setFavoritesOnly] = useState(false);
  const bases = new Map(query.data?.map((app) => [app.base_id, app.base_name]));
  const selected = bases.has(base) ? base : '';
  const term = search.trim().toLocaleLowerCase();
  const filtered = Boolean(term || selected || favoritesOnly);
  const visible = (query.data ?? []).filter((app) => (!selected || selected === app.base_id) &&
    (!favoritesOnly || preferences.favorites.includes(app.id)) && (!term ||
      [app.name, app.base_name, ...app.sources.map((source) => source.organization)]
        .some((value) => value.toLocaleLowerCase().includes(term))));
  const names = new Intl.Collator(i18n.language, { numeric: true, sensitivity: 'base' });
  visible.sort((a, b) => (sort === 'recent' ? (preferences.recent[b.id] ?? 0) - (preferences.recent[a.id] ?? 0) : 0) ||
    names.compare(a.name, b.name) || names.compare(a.base_name, b.base_name));

  const listReady = Boolean(query.data);
  useEffect(() => { if (listReady) completeGuideStep(me.id, 'applications'); }, [me.id, listReady]);
  const refresh = useEffectEvent(() => {
    query.reload();
    setPreferences(applicationPreferences(me.id));
  });
  useEffect(() => {
    const onReturn = () => { if (!document.hidden) refresh(); };
    const onRestore = (event: PageTransitionEvent) => { if (event.persisted) onReturn(); };
    window.addEventListener('pageshow', onRestore);
    document.addEventListener('visibilitychange', onReturn);
    return () => {
      window.removeEventListener('pageshow', onRestore);
      document.removeEventListener('visibilitychange', onReturn);
    };
  }, []);

  function resetFilters() {
    setSearch('');
    setBase('');
    setFavoritesOnly(false);
  }

  const title = t('pages.personalApplications');
  return (
    <PageContainer title={title} breadcrumbs={[{ title: t('pages.account'), path: '/account' }, { title }]}
      onRefresh={query.reload}>
      {restricted && <Alert severity="info">
        <Stack spacing={1}>
          <Typography variant="body2">{t('management:account.restrictedSession')}</Typography>
          <Stack direction="row" useFlexGap sx={{ gap: 0.5, flexWrap: 'wrap' }}>
            <Button size="small" component={Link} to="/account?view=profile">{t('pages.profile')}</Button>
            <Button size="small" component={Link} to={messagePath(true)}>{t('pages.messages')}</Button>
            <Button size="small" component={Link} to={memberAuditPath()}>{t('pages.personalAudit')}</Button>
          </Stack>
        </Stack>
      </Alert>}
      <Resource query={query} loadingShape="fields">{(apps) => apps.length ? (
        <Stack spacing={2}>
          <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 12rem), 1fr))' }}>
            <Field type="search" label={t('management:workspace.searchApplications')} value={search}
              onChange={(event) => setSearch(event.target.value)} />
            {bases.size > 1 && <Field select label={t('management:workspace.base')} value={selected}
              onChange={(event) => setBase(event.target.value)} slotProps={{ select: { displayEmpty: true } }}>
              {option('', t('management:workspace.allApplicationBases'))}
              {[...bases].map(([id, name]) => option(id, name))}
            </Field>}
            <Field select label={t('management:workspace.applicationSort')} value={sort} onChange={(event) => setSort(event.target.value)}>
              {option('name', t('management:workspace.sortApplicationName'))}
              {option('recent', t('management:workspace.sortApplicationRecent'))}
            </Field>
          </Box>
          <Stack direction="row" useFlexGap sx={{ alignItems: 'center', gap: 1, flexWrap: 'wrap', justifyContent: 'space-between' }}>
            <Typography role="status" variant="body2" color="text.secondary">
              {t('management:workspace.applicationCount', { count: visible.length })}
            </Typography>
            <Stack direction="row" useFlexGap sx={{ gap: 1, flexWrap: 'wrap' }}>
              <Button variant={favoritesOnly ? 'contained' : 'outlined'} aria-pressed={favoritesOnly}
                startIcon={<StarBorderRounded />} onClick={() => setFavoritesOnly((value) => !value)}>
                {t('management:workspace.favoritesOnly')}
              </Button>
              {filtered && <Button onClick={resetFilters}>{t('management:workspace.resetApplicationFilters')}</Button>}
            </Stack>
          </Stack>
          {visible.length ? (
            <Box sx={{ display: 'grid', alignItems: 'start', gap: 1.5, gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 20rem), 1fr))' }}>
              {visible.map((app) => <ApplicationCard key={app.id} app={app} restricted={restricted} refresh={query.reload}
                favorite={preferences.favorites.includes(app.id)} onFavorite={() => {
                  const favorites = preferences.favorites.includes(app.id)
                    ? preferences.favorites.filter((id) => id !== app.id) : [...preferences.favorites, app.id];
                  saveApplicationFavorites(me.id, favorites);
                  setPreferences({ ...preferences, favorites });
                }} />)}
            </Box>
          ) : <Alert severity="info">{t('management:workspace.noMatchingApplications')}</Alert>}
        </Stack>
      ) : (
        <Alert severity="info">
          <Stack spacing={1}>
            <Typography variant="body2">{t('management:workspace.applicationEmpty')}</Typography>
            <Button component={Link} to={restricted || me.system_admin ? '/manual#applications' : '/account/requests?action=create'}
              size="small" sx={{ alignSelf: 'flex-start' }}>
              {t(restricted || me.system_admin ? 'management:workspace.applicationHelp' : 'management:account.request.title')}
            </Button>
          </Stack>
        </Alert>
      )}</Resource>
    </PageContainer>
  );
}

function ApplicationCard({ app, restricted, favorite, onFavorite, refresh }: {
  app: PersonalApplication; restricted: boolean; favorite: boolean; onFavorite: () => void; refresh: () => void;
}) {
  const { t } = useTranslation('management');
  const label = useDomainLabel();
  const availability = app.available ? t('workspace.useRegistration') : app.unavailable_reason === 'registration_paused'
    ? t('workspace.applicationPaused') : t('workspace.unavailableRegistration');
  const sourceCount = Number(app.base_member) + Number(app.base_duty) + app.sources.length;
  const favoriteLabel = t(favorite ? 'workspace.unfavoriteApplication' : 'workspace.favoriteApplication', { name: app.name });
  return <Section title={app.name} action={<IconButton aria-label={favoriteLabel} aria-pressed={favorite} onClick={onFavorite}>
    {favorite ? <StarRounded color="primary" /> : <StarBorderRounded />}
  </IconButton>}>
    <Stack direction="row" spacing={1.25} sx={{ alignItems: 'center', minWidth: 0 }}>
      <ApplicationLogo app={app} />
      <Box sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
        <Typography variant="body2">{app.base_name}</Typography>
        <Typography variant="body2" color="text.secondary">{availability}</Typography>
      </Box>
      <StatusChip state={app.state} />
    </Stack>
    {restricted ? <Typography variant="body2" color="text.secondary">{t('workspace.crossBaseUse')}</Typography> : sourceCount > 0 && (
      <Box component="details" sx={{ pt: 1, borderTop: 1, borderColor: 'divider', overflowWrap: 'anywhere' }}>
        <Box component="summary" sx={{ cursor: 'pointer', typography: 'body2', fontWeight: 600, py: 0.5 }}>
          {t('workspace.applicationSources', { count: sourceCount })}
        </Box>
        <Stack component="ul" spacing={0.5} sx={{ mt: 0.5, mb: 0, ps: 2.5 }}>
          {app.base_member && <Typography component="li" variant="body2">{t('workspace.baseMembershipRule')}</Typography>}
          {app.base_duty && <Typography component="li" variant="body2">{t('workspace.baseDutyRule')}</Typography>}
          {app.sources.map((source) => <Typography component="li" key={source.id} variant="body2">
            {source.organization} · {label(source.kind)}
          </Typography>)}
        </Stack>
      </Box>
    )}
    {app.quick_login ? <ApplicationLaunchButton id={app.id} name={app.name} refresh={refresh} /> : (
      <Stack spacing={0.5} sx={{ alignItems: 'flex-start' }}>
        <Typography variant="body2" color="text.secondary">
          {t(app.available ? 'workspace.applicationNoLaunch' : 'workspace.applicationSupport')}
        </Typography>
        <Button component={Link} to="/manual#applications" size="small">{t('workspace.applicationHelp')}</Button>
      </Stack>
    )}
  </Section>;
}
