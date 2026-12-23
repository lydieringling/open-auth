import { useCallback, useEffect, useRef, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router';
import Accordion from '@mui/material/Accordion';
import AccordionDetails from '@mui/material/AccordionDetails';
import AccordionSummary from '@mui/material/AccordionSummary';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import Typography from '@mui/material/Typography';
import useMediaQuery from '@mui/material/useMediaQuery';
import ExpandMoreRounded from '@mui/icons-material/ExpandMoreRounded';
import { useTranslation } from 'react-i18next';
import type { Organization } from '../../api/management';
import { Failure, LoadingSkeleton } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import Section from '../../components/common/Section';
import Field from '../../components/forms/Field';
import DialogsProvider from '../../hooks/useDialogs/DialogsProvider';
import { canViewPersonnel, usePersonnelWorkspace, type PersonnelGrant, type PersonnelScope } from '../../hooks/usePersonnelWorkspace';
import { useResource } from '../../hooks/useResource';
import { useUnsavedChanges } from '../../hooks/useUnsavedChanges';
import { personnelListPage, personnelPagePath, personnelParentPage, personnelPath, readPersonnelLocation } from '../../router/personnelRoutes';
import { useSession } from '../../router/session';
import { usePersonnelActions } from './personnel/api';
import ConfirmationPanel from './personnel/ConfirmationPanel';
import { AuditPanel } from './personnel/AuditPanel';
import GrantsPanel from './personnel/GrantsPanel';
import { factKinds, usePersonnelLabel } from './personnel/model';
import PeoplePanel from './personnel/PeoplePanel';
import { Instant, OperationFeedback } from './personnel/Presentation';
import RequestsPanel from './personnel/RequestsPanel';
import type { PersonnelPage, PersonnelPanelProps, PersonnelRole, PersonnelTab } from './personnel/panel';

interface RoleChoice {
  id: string;
  role: PersonnelRole;
  grant?: PersonnelGrant;
  scope: PersonnelScope;
}

function selectionFor(choice: RoleChoice) {
  return { id: choice.id, version: choice.grant?.version };
}

function fieldsFor(choice: RoleChoice) {
  return choice.grant?.scope.fields ?? ['position'];
}

function tabsFor(choice: RoleChoice): PersonnelTab[] {
  const { role, scope } = choice;
  const fields = fieldsFor(choice);
  const hasFacts = factKinds.some(kind => fields.includes(kind));
  return [
    ...(hasFacts || fields.includes('history') || fields.includes('export') ? ['people' as const] : []),
    ...(hasFacts && (role === 'editor' || role === 'duty') ? ['requests' as const] : []),
    ...(hasFacts && (role === 'reviewer' || role === 'lead') ? ['tasks' as const] : []),
    ...(role === 'lead' || role === 'duty' && scope.org_id === scope.base_id ? ['grants' as const] : []),
    ...(fields.includes('audit') && !choice.grant?.scope.org_id ? ['audit' as const] : []),
    ...(role === 'lead' && fields.includes('confirm') ? ['confirmation' as const] : []),
  ];
}

function defaultPage(choice: RoleChoice) {
  const tabs = tabsFor(choice);
  const preferred = choice.role === 'reviewer' ? 'tasks' : choice.role === 'lead' ? 'grants' : 'people';
  const tab = tabs.includes(preferred) ? preferred : tabs[0];
  return tab ? personnelListPage(tab) : undefined;
}

function authorizedPage(choice: RoleChoice, page: PersonnelPage) {
  if (!tabsFor(choice).includes(page.tab)) return false;
  if (page.tab === 'people' && page.mode !== 'list') {
    const fields = fieldsFor(choice);
    if ((page.mode === 'history' || page.asOf) && !fields.includes('history')) return false;
    if (page.mode === 'change') return choice.role === 'editor' && factKinds.some(kind => fields.includes(kind));
    if (page.mode === 'position') return choice.role === 'duty';
  }
  if (page.tab === 'grants' && page.mode === 'pause') return choice.role === 'duty';
  return true;
}

export default function Personnel() {
  return <DialogsProvider><PersonnelWorkspace /></DialogsProvider>;
}

function PersonnelWorkspace() {
  const { t } = useTranslation(['personnel', 'navigation', 'common']);
  const { me } = useSession();
  const location = useLocation();
  const navigate = useNavigate();
  const route = readPersonnelLocation(location.pathname, location.search);
  const query = usePersonnelWorkspace();
  const eligible = canViewPersonnel(me);
  const [blocked, setBlocked] = useState<{ error: unknown; workspace: typeof query.data }>();
  const currentWorkspace = useRef(query.data);
  currentWorkspace.current = query.data;
  const onPermissionLost = useCallback((error: unknown) => {
    setBlocked({ error, workspace: currentWorkspace.current });
  }, []);
  const invalid = Boolean(blocked && (query.loading || query.error || query.data === blocked.workspace));
  if (blocked && !invalid) setBlocked(undefined);

  const choices: RoleChoice[] = eligible && query.data && !query.error && !invalid ? [
    ...(query.data.grants ?? []).flatMap(grant => ['lead', 'editor', 'reviewer'].includes(grant.role) ? [{
      id: grant.id, grant, role: grant.role as PersonnelRole, scope: { base_id: query.data!.base_id, grant_id: grant.id },
    }] : []),
    ...(query.data.duties ?? []).filter(duty => duty.duty_id && duty.org_id).map(duty => ({
      id: duty.duty_id!, role: 'duty' as const, scope: duty,
    })),
  ] : [];
  const directory = useResource<Organization[]>(choices.length ? '/management/directory' : null);
  const selection = route?.selection;
  const main = !route?.page || route.page.mode === 'list';
  const current = route && (selection
    ? choices.find(row => row.id === selection.id && (selection.version === undefined || row.grant?.version === selection.version))
    : main ? choices.find(row => row.role === 'reviewer') ?? choices[0] : undefined);
  const page = route?.page ?? (current && defaultPage(current));

  // Record the actual authority and version in the address, so a refresh or
  // login return cannot silently choose a different role on a child page.
  useEffect(() => {
    if (!current || query.loading) return;
    const target = personnelPagePath(page, selectionFor(current));
    if (target !== location.pathname + location.search) void navigate(target, { replace: true });
  }, [location.pathname, location.search, current, page, query.loading, navigate]);

  function scopeName(choice: RoleChoice) {
    const orgId = choice.scope.org_id || choice.grant?.scope.org_id;
    if (!orgId) return t('workspace.baseScope');
    const relation = [...me.duties, ...me.memberships].find(row => row.organization_id === orgId);
    const org = directory.data?.find(row => row.id === orgId);
    return (relation ? [relation.name, relation.ancestor_path].filter(Boolean).join(' · ') : org?.name)
      || t('grants.scopeFallback', { id: orgId });
  }

  function selectRole(id: string) {
    const choice = choices.find(row => row.id === id);
    if (choice && (choice.id !== current?.id || choice.grant?.version !== current?.grant?.version))
      void navigate(personnelPagePath(defaultPage(choice), selectionFor(choice)), { replace: true });
  }

  function reload() {
    query.reload();
    directory.reload();
  }

  if (current) return <RoleWorkspace key={current.id + ':' + (current.grant?.version ?? '')}
    choice={current} choices={choices} page={page} organizations={directory.data ?? []} scopeName={scopeName}
    selectRole={selectRole} reloadWorkspace={reload} onPermissionLost={onPermissionLost} verifying={query.loading} />;

  const title = t('workspace.title');
  const back = main ? '/account' : personnelPagePath(undefined, selection);
  return <PageContainer title={title} description={t('workspace.description')} onRefresh={reload}
    breadcrumbs={[{ title: t('navigation:pages.orgWorkspace') }, { title }]} back={{ to: back }}>
    {!eligible && <Alert severity="warning">{t('self.denied')}</Alert>}
    {eligible && !route && <>
      <Alert severity="warning">{t('workspace.invalidPage')}</Alert>
      <Button variant="outlined" component={Link} to={personnelPath} sx={{ alignSelf: 'flex-start' }}>{t('workspace.returnWorkspace')}</Button>
    </>}
    {eligible && route && invalid && blocked && <Section title={t('workspace.role')}>
      <Failure error={blocked.error} />
      <Alert severity="warning">{t('workspace.denied')}</Alert>
      <Button variant="outlined" onClick={reload} sx={{ alignSelf: 'flex-start' }}>{t('workspace.refreshRoles')}</Button>
    </Section>}
    {eligible && route && !invalid && query.error !== undefined && <Failure error={query.error} retry={reload} />}
    {eligible && route && !invalid && !query.error && !query.data && query.loading && <LoadingSkeleton shape="fields" />}
    {eligible && route && !invalid && query.data && !query.error && <Section title={t('workspace.role')}>
      {(selection || !main) && <Alert severity="warning">{t('workspace.roleChanged')}</Alert>}
      {main && choices.length > 0 && <RoleField choices={choices} scopeName={scopeName} value="" disabled={query.loading} onChange={selectRole} />}
      {!choices.length && <Alert severity="info">{t('workspace.noRole')}</Alert>}
      <Stack direction="row" useFlexGap sx={{ gap: 1, flexWrap: 'wrap' }}>
        <Button component={Link} to={back} variant="outlined">{t(main ? 'workspace.returnAccount' : 'workspace.returnWorkspace')}</Button>
        <Button onClick={reload}>{t('workspace.refreshRoles')}</Button>
      </Stack>
    </Section>}
  </PageContainer>;
}

function RoleField({ choices, value, disabled, onChange, scopeName }: {
  choices: RoleChoice[]; value: string; disabled: boolean; onChange: (id: string) => void; scopeName: (choice: RoleChoice) => string;
}) {
  const { t } = useTranslation('personnel');
  const label = usePersonnelLabel();
  return <Box sx={{ maxWidth: '42rem' }}>
    <Field label={t('workspace.role')} select value={value} disabled={disabled} onChange={event => onChange(event.target.value)}
      sx={{ '& .MuiOutlinedInput-root': { height: 'auto', minHeight: '2.5rem' },
        '& .MuiSelect-select': { whiteSpace: 'normal', overflowWrap: 'anywhere', pr: 3, boxSizing: 'border-box' } }}>
      {!value && <MenuItem value="" disabled>—</MenuItem>}
      {choices.map(row => <MenuItem key={row.id} value={row.id} sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere' }}>
        {t('workspace.roleAndScope', { role: label(row.role), scope: scopeName(row) })}{row.grant && ' · #' + row.id.slice(-8)}
      </MenuItem>)}
    </Field>
  </Box>;
}

function RoleWorkspace({ choice, choices, page, organizations, scopeName, selectRole, reloadWorkspace, onPermissionLost, verifying }: {
  choice: RoleChoice; choices: RoleChoice[]; page?: PersonnelPage; organizations: Organization[];
  scopeName: (choice: RoleChoice) => string; selectRole: (id: string) => void; reloadWorkspace: () => void;
  onPermissionLost: (error: unknown) => void; verifying: boolean;
}) {
  const { t } = useTranslation(['personnel', 'navigation', 'common']);
  const label = usePersonnelLabel();
  const navigate = useNavigate();
  const location = useLocation();
  const actions = usePersonnelActions(onPermissionLost);
  const [dirty, setDirty] = useState(false);
  const compact = useMediaQuery(theme => theme.breakpoints.down('sm'));
  const [expanded, setExpanded] = useState(!compact);
  const [refresh, setRefresh] = useState(0);
  const [completion, setCompletion] = useState<string>();
  const completedPath = useRef<string>(undefined);
  const address = location.pathname + location.search;
  const lastAddress = useRef(address);
  const busy = actions.busy || actions.uncertain;
  const locked = busy || Boolean(completion);
  useUnsavedChanges(dirty || busy);

  useEffect(() => {
    if (lastAddress.current === address) return;
    lastAddress.current = address;
    actions.clearError();
    if (completedPath.current !== address) actions.clearReceipt();
    completedPath.current = undefined;
    setDirty(false);
  }, [address, actions]);

  useEffect(() => {
    if (!completion || busy || dirty || verifying) return;
    // Let the unsaved-changes provider release its blocker after a known
    // successful write before replacing the completed form's history entry.
    const frame = requestAnimationFrame(() => {
      completedPath.current = completion;
      setCompletion(undefined);
      void navigate(completion, { replace: true });
    });
    return () => cancelAnimationFrame(frame);
  }, [completion, busy, dirty, verifying, navigate]);

  const selection = selectionFor(choice);
  const tabs = tabsFor(choice);
  const main = !page || page.mode === 'list';
  const allowed = !page || authorizedPage(choice, page);
  const selected = allowed ? page : undefined;
  const workspaceTitle = t('workspace.title');

  function titleFor(view?: PersonnelPage) {
    if (!view || view.mode === 'list') return workspaceTitle;
    if (view.tab === 'people') {
      if (view.mode === 'history') return t('people.showRevision');
      if (view.mode === 'change') return t('people.prepare');
      if (view.mode === 'position') return t('people.preparePosition');
      return t('people.details');
    }
    if (view.tab === 'requests' || view.tab === 'tasks') {
      if (view.mode === 'review') return t('requests.reviewAction');
      if (view.mode === 'withdraw') return t('requests.withdraw');
      if (view.mode === 'cancel') return t('requests.cancelTitle');
      return t('requests.details');
    }
    if (view.tab === 'grants') {
      if (view.mode === 'issue') return t(choice.role === 'lead' ? 'grants.titleLead' : 'grants.appoint');
      if (view.mode === 'pause') return t('grants.pause');
      if (view.mode === 'revoke') return t(choice.role === 'duty' ? 'grants.dismissLead' : 'grants.revoke');
      return t('grants.current');
    }
    return t('confirmation.title');
  }

  function openPage(next?: PersonnelPage) {
    if (locked || verifying) return;
    void navigate(personnelPagePath(next, selection));
  }

  function completePage(next: PersonnelPage) {
    setDirty(false);
    setCompletion(personnelPagePath(next, selection));
  }

  function reload() {
    if (locked) return;
    reloadWorkspace();
    setRefresh(value => value + 1);
  }

  const title = titleFor(page);
  const parent = page && allowed ? personnelParentPage(page) : defaultPage(choice);
  const list = page && tabs.includes(page.tab) ? personnelListPage(page.tab) : defaultPage(choice);
  const roleName = t('workspace.roleAndScope', { role: label(choice.role), scope: scopeName(choice) });
  const breadcrumbs = [{ title: t('navigation:pages.orgWorkspace') }, ...(main ? [{ title }] : [
    { title: workspaceTitle, path: personnelPagePath(list, selection) },
    ...(parent && parent.mode !== 'list' ? [{ title: titleFor(parent), path: personnelPagePath(parent, selection) }] : []),
    { title },
  ])];
  const props: PersonnelPanelProps = {
    role: choice.role, scope: choice.scope, grant: choice.grant, fields: fieldsFor(choice), organizations,
    refresh, actions, setDirty, onPermissionLost, openPage, completePage,
  };
  return <PageContainer title={title} description={main ? t('workspace.description') : roleName} breadcrumbs={breadcrumbs}
    onRefresh={reload} back={main ? { to: '/account' } : { onClick: () => openPage(parent) }}>
    {main && <>
      <Accordion expanded={expanded} onChange={(_, value) => setExpanded(value)} variant="outlined" disableGutters>
        <AccordionSummary id="personnel-working-role" aria-controls="personnel-working-role-fields" expandIcon={<ExpandMoreRounded />}>
          <Stack spacing={0.25} sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
            <Typography variant="subtitle2">{t('workspace.role')}</Typography>
            <Typography variant="body2" color="text.secondary">{roleName}{choice.grant && ' · #' + choice.id.slice(-8)}</Typography>
          </Stack>
        </AccordionSummary>
        <AccordionDetails>
          <Stack spacing={1.5}>
            <RoleField choices={choices} scopeName={scopeName} value={choice.id} disabled={locked || verifying} onChange={selectRole} />
            <Typography variant="body2">{t('workspace.scope')} · {scopeName(choice)}
              {choice.grant?.scope.include_children && ' · ' + t('workspace.children')}
              {choice.role === 'duty' && ' · ' + t('workspace.direct')}
            </Typography>
            <Typography variant="body2" color="text.secondary">
              {t(choice.role === 'duty' && choice.scope.org_id === choice.scope.base_id ? 'workspace.baseDuty' : `workspace.${choice.role}`)}
            </Typography>
            {choice.grant && <>
              <Stack direction="row" useFlexGap sx={{ gap: 0.5, flexWrap: 'wrap', alignItems: 'center' }}>
                <Typography variant="caption">{t('workspace.fields')}</Typography>
                {choice.grant.scope.fields.map(field => <Chip key={field} size="small" variant="outlined" label={label(field)} />)}
                {!choice.grant.scope.fields.length && <Typography variant="caption">{t('workspace.noFields')}</Typography>}
              </Stack>
              <Typography variant="caption" color="text.secondary">{t('workspace.until')} · {choice.grant.until
                ? <Instant value={choice.grant.until} /> : t('workspace.endOpen')}</Typography>
            </>}
          </Stack>
        </AccordionDetails>
      </Accordion>
      {tabs.length > 0 && <Tabs value={selected?.tab ?? false} onChange={(_, tab: PersonnelTab) => openPage(personnelListPage(tab))}
        aria-label={workspaceTitle} variant="scrollable" scrollButtons="auto" allowScrollButtonsMobile
        sx={{ '& .MuiTab-root, & .MuiTabs-indicator': { transition: 'none' } }}>
        {tabs.map(tab => <Tab key={tab} value={tab} label={t(`workspace.${tab}`)} disabled={locked || verifying}
          id={'personnel-tab-' + tab} aria-controls={'personnel-panel-' + tab} />)}
      </Tabs>}
    </>}
    <OperationFeedback actions={actions} />
    {!allowed && <Alert severity="warning">{t('workspace.invalidPage')}</Alert>}
    {!page && <Alert severity="info">{t('workspace.noMatter')}</Alert>}
    <Box inert={locked || verifying} role={main && selected ? 'tabpanel' : undefined}
      id={main && selected ? 'personnel-panel-' + selected.tab : undefined}
      aria-labelledby={main && selected ? 'personnel-tab-' + selected.tab : undefined}
      sx={{ minWidth: 0, display: 'flex', flexDirection: 'column', gap: 2,
        '& .MuiButton-root, & .MuiInputLabel-root': { transition: 'none' },
        '& .MuiButton-root:focus-visible, & .MuiIconButton-root:focus-visible': {
          outline: '2px solid currentColor', outlineOffset: 2,
        },
      }}>
      {tabs.includes('people') && <PeoplePanel {...props} page={selected?.tab === 'people' ? selected : undefined} />}
      {tabs.includes('requests') && <RequestsPanel {...props} view="requests" page={selected?.tab === 'requests' ? selected : undefined} />}
      {tabs.includes('tasks') && <RequestsPanel {...props} view="tasks" page={selected?.tab === 'tasks' ? selected : undefined} />}
      {selected?.tab === 'audit' && <AuditPanel {...props} />}
      {selected?.tab === 'grants' && <GrantsPanel {...props} page={selected} />}
      {selected?.tab === 'confirmation' && (selected.mode === 'confirm' ? <ConfirmationPanel {...props} /> : <Section title={t('confirmation.title')}>
        <Typography variant="body2" color="text.secondary">{t('confirmation.description')}</Typography>
        <Button variant="contained" sx={{ alignSelf: 'flex-start' }} onClick={() => openPage({ tab: 'confirmation', mode: 'confirm' })}>
          {t('confirmation.title')}
        </Button>
      </Section>)}
    </Box>
  </PageContainer>;
}
