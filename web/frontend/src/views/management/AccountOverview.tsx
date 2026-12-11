import { useId, useState } from 'react';
import ExpandMoreRounded from '@mui/icons-material/ExpandMoreRounded';
import CheckCircleOutlineRounded from '@mui/icons-material/CheckCircleOutlineRounded';
import CircleOutlined from '@mui/icons-material/CircleOutlined';
import Accordion from '@mui/material/Accordion';
import AccordionDetails from '@mui/material/AccordionDetails';
import AccordionSummary from '@mui/material/AccordionSummary';
import Alert from '@mui/material/Alert';
import UserAvatar from '../../components/common/UserAvatar';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { EMPTY_ID, type CursorPage, type DirectoryNode, type PersonalApplication, type Relation } from '../../api/management';
import { memberAuditPath, messagePath, type MemberAuditEntry } from '../../api/messages';
import { Resource } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import Section from '../../components/common/Section';
import StatusChip from '../../components/common/StatusChip';
import { useResource } from '../../hooks/useResource';
import { useUnreadMessages } from '../../hooks/useUnreadMessages';
import { useWorkbenchSummary } from '../../hooks/useWorkbenchSummary';
import { useActivityActionLabel } from '../../i18n/useMessageLabel';
import { useSession } from '../../router/session';
import { useAccountTime } from '../../time/useAccountTime';
import ApplicationLaunchButton from './ApplicationLaunchButton';
import ApplicationLogo from './ApplicationLogo';
import { completeGuideStep, guideProgress } from './personalPreferences';

export default function AccountOverview() {
  const { t } = useTranslation(['management', 'navigation']);
  const { me, profile, reload: reloadSession } = useSession();
  const restricted = me.kind === 'cross_base';
  const showOrganizations = !restricted && !me.system_admin;
  const organizationsPath = '/account/organizations';
  const base = useResource<DirectoryNode[]>(showOrganizations && me.base_id !== EMPTY_ID ? '/management/directory/' + me.base_id + '/path' : null);
  const apps = useResource<PersonalApplication[]>(showOrganizations ? '/management/me/applications' : null);
  const audit = useResource<CursorPage<MemberAuditEntry>>('/profile/audit');
  const unread = useUnreadMessages();
  const summary = useWorkbenchSummary('personal');
  const pendingRequests = summary.data?.counts.requests_pending;
  const actionLabel = useActivityActionLabel();
  const { format } = useAccountTime();
  const title = t('navigation:pages.account');
  const name = profile.data?.display_name ?? me.display_name;

  function refresh() {
    reloadSession();
    profile.reload();
    base.reload();
    apps.reload();
    audit.reload();
    unread.reload();
    summary.reload();
  }

  return <PageContainer title={title} breadcrumbs={[{ title }]} onRefresh={refresh}>
    {restricted && <Alert severity="info">{t('account.restrictedSession')}</Alert>}
    <Section title={t('account.identity')} action={<Stack direction="row" spacing={0.5}>
      <StatusChip state={me.state} />{me.frozen && <StatusChip state="frozen" />}
    </Stack>}>
      <Stack direction="row" spacing={{ xs: 1.5, sm: 2 }} sx={{ alignItems: 'center', overflowWrap: 'anywhere' }}>
        <UserAvatar user={me} profile={profile.data} size="overview" />
        <Box sx={{ minWidth: 0 }}>
          <Typography variant="subtitle1" sx={{ fontWeight: 600 }}>{name}</Typography>
          <Typography variant="body2" color="text.secondary">{t('account.loginName', { loginName: me.login_name })}</Typography>
          {base.data?.[0] && <Typography variant="body2" color="text.secondary">{t('workspace.base')} · {base.data[0].name}</Typography>}
          {profile.data?.hire_date && <Typography variant="body2" color="text.secondary">{t('hireDate.label')} · {profile.data.hire_date}</Typography>}
        </Box>
      </Stack>
      <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1 }}>
        <Button component={Link} to="/account?view=profile" variant="contained">{t('navigation:pages.profile')}</Button>
        {!restricted && <Button component={Link} to="/account?view=security" variant="outlined">{t('account.security')}</Button>}
        {!me.system_admin && <Button component={Link} to="/account/applications" variant="outlined">{t('navigation:pages.personalApplications')}</Button>}
      </Stack>
    </Section>

    <Box sx={{ display: 'grid', alignItems: 'start', gap: 2, gridTemplateColumns: { xs: 'minmax(0, 1fr)', md: 'repeat(2, minmax(0, 1fr))' } }}>
      <Section title={t('account.tasks')}>
        <List disablePadding>
          {!restricted && <ListItem disablePadding>
            <ListItemButton component={Link} to="/account/requests" sx={{ px: 0 }}>
              <ListItemText primary={t('navigation:pages.personalRequests')}
                secondary={pendingRequests !== undefined && t('account.pendingRequests', { count: pendingRequests })} />
            </ListItemButton>
          </ListItem>}
          <ListItem disablePadding>
            <ListItemButton component={Link} to={messagePath(restricted)} sx={{ px: 0 }}>
              <ListItemText primary={t('navigation:pages.messages')}
                secondary={unread.data && t('account.unreadMessages', { count: unread.data.unread })} />
            </ListItemButton>
          </ListItem>
        </List>
      </Section>
      {showOrganizations && <FirstUseGuide />}

      {showOrganizations && <Section title={t('account.relations.title')} action={<Button component={Link} to={organizationsPath}
        onClick={() => completeGuideStep(me.id, 'organization')}>{t('navigation:pages.browseOrganizations')}</Button>}>
        {!me.memberships.length && !me.duties.length ? <Typography variant="body2" color="text.secondary">{t('account.relations.empty')}</Typography> : (
          <Stack spacing={1}>
            <Relations relations={me.memberships} roster />
            <Relations relations={me.duties} />
          </Stack>
        )}
      </Section>}
      <Section title={t('account.recentAudit')} action={<Button component={Link} to={memberAuditPath()}>{t('navigation:pages.personalAudit')}</Button>}>
        <Resource query={audit}>{({ data }) => data.length ? <List disablePadding>
          {data.slice(0, 3).map((entry) => <ListItem key={entry.id} disablePadding divider>
            <ListItemButton component={Link} to={memberAuditPath(entry.id)} sx={{ px: 0 }}>
              <ListItemText primary={entry.changes.map((change) => actionLabel(change.action)).join(' · ')}
                secondary={format(entry.occurred_at)} slotProps={{ primary: { sx: { overflowWrap: 'anywhere' } } }} />
            </ListItemButton>
          </ListItem>)}
        </List> : <Typography variant="body2" color="text.secondary">{t('personalAudit.empty')}</Typography>}</Resource>
      </Section>
    </Box>
    {showOrganizations && <Section title={t('navigation:pages.personalApplications')}
      action={<Button component={Link} to="/account/applications">{t('account.allApplications')}</Button>}>
      <Resource query={apps}>{(data) => data.length ? <Box sx={{ display: 'grid', gap: 1.5, alignItems: 'start',
        gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 13rem), 1fr))' }}>
        {data.slice(0, 4).map((app) => <Stack key={app.id} spacing={1.5} sx={{ minWidth: 0, p: 1.5, border: 1, borderColor: 'divider', borderRadius: 1 }}>
          <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <ApplicationLogo app={app} />
            <Box sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
              <Typography variant="body2" sx={{ fontWeight: 600 }}>{app.name}</Typography>
              <Typography variant="caption" color="text.secondary">{t(app.available ? 'workspace.useRegistration' : 'workspace.unavailableRegistration')}</Typography>
            </Box>
          </Stack>
          {app.quick_login && <ApplicationLaunchButton id={app.id} name={app.name} refresh={apps.reload} />}
        </Stack>)}
      </Box> : <Typography variant="body2" color="text.secondary">{t('workspace.applicationEmpty')}</Typography>}</Resource>
    </Section>}
  </PageContainer>;
}

function FirstUseGuide() {
  const { t } = useTranslation('management');
  const { me } = useSession();
  const guideId = useId();
  const [completed] = useState(() => guideProgress(me.id));
  const organization = me.memberships[0]?.organization_id ?? me.duties[0]?.organization_id;
  const steps = [
    { step: 'profile', title: t('account.guideProfile'), path: '/account?view=profile' },
    { step: 'organization', title: t('account.guideOrganization'), path: '/account/organizations' + (organization ? '/' + organization : '') },
    { step: 'applications', title: t('account.guideApplications'), path: '/account/applications' },
  ] as const;
  return <Accordion component="section" variant="outlined" defaultExpanded={completed.size < steps.length} disableGutters
    slotProps={{ heading: { component: 'h2' } }} sx={{ minWidth: 0, '&::before': { display: 'none' } }}>
    <AccordionSummary id={guideId} aria-controls={guideId + '-steps'} expandIcon={<ExpandMoreRounded />}>
      <Typography component="span" variant="h6">{t('account.firstUse')}</Typography>
    </AccordionSummary>
    <AccordionDetails>
      <List disablePadding>
        {steps.map(({ step, title, path }) => <ListItem key={step} disablePadding>
          <ListItemButton component={Link} to={path} onClick={step === 'organization' ? () => completeGuideStep(me.id, step) : undefined}
            sx={{ gap: 1, px: 0 }}>
            {completed.has(step) ? <CheckCircleOutlineRounded fontSize="small" color="success" /> : <CircleOutlined fontSize="small" color="action" />}
            <ListItemText primary={title} secondary={completed.has(step) ? t('account.guideCompleted') : undefined} />
          </ListItemButton>
        </ListItem>)}
      </List>
      {!organization && <Button component={Link} to="/account/requests?action=create">{t('account.request.title')}</Button>}
    </AccordionDetails>
  </Accordion>;
}

function Relations({ relations, roster }: { relations: Relation[]; roster?: boolean }) {
  const { t } = useTranslation('management');
  if (!relations.length) return null;
  const relationType = t(roster ? 'account.relations.member' : 'account.relations.administrator');
  return <List aria-label={relationType} dense disablePadding>
    {relations.map((relation) => {
      const route = '/account/organizations/' + relation.organization_id;
      const path = [relation.ancestor_path, relation.name].filter(Boolean).join(' / ');
      return <ListItem key={relation.id} disableGutters divider sx={{ flexWrap: 'wrap', gap: 0.5 }}>
        <ListItemText primary={path} secondary={relationType} sx={{ minWidth: 0, overflowWrap: 'anywhere' }} />
        <Button component={Link} to={route} size="small" aria-description={relation.name}>
          {t('workspace.openTree')}
        </Button>
        {roster && <Button component={Link} size="small" to={route + '/members'}
          aria-label={`${t('account.roster.open')} · ${t('account.roster.title', { organization: relation.name })}`}>
          {t('account.roster.open')}
        </Button>}
      </ListItem>;
    })}
  </List>;
}
