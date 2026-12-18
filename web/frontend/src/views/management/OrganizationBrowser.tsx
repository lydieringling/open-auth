import { useEffect, useRef, useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import useMediaQuery from '@mui/material/useMediaQuery';
import type { Theme } from '@mui/material/styles';
import { useTranslation } from 'react-i18next';
import { Link, useLocation, useNavigate, useParams } from 'react-router';
import { EMPTY_ID, type DirectoryNode, type Organization } from '../../api/management';
import { Resource } from '../../components/common/Feedback';
import OrganizationChildren from '../../components/common/OrganizationChildren';
import OrganizationTree from '../../components/common/OrganizationTree';
import PageContainer from '../../components/common/PageContainer';
import { RecordMissing } from '../../components/common/RecordPage';
import Section from '../../components/common/Section';
import StatusChip from '../../components/common/StatusChip';
import Field from '../../components/forms/Field';
import { useResource } from '../../hooks/useResource';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { useSession } from '../../router/session';
import OrganizationRoster from './OrganizationRoster';

const treePath = '/account/organizations';
const nodePath = (id: string) => '/management/directory/' + id + '/path';

const directoryLimit = 250;

export default function OrganizationBrowser() {
  const { t } = useTranslation(['management', 'navigation', 'errors']);
  const { me, reload } = useSession();
  const { orgId } = useParams();
  const { pathname, state } = useLocation();
  const desktop = useMediaQuery((theme: Theme) => theme.breakpoints.up('md'));
  const id = orgId?.toLowerCase();
  const navigate = useNavigate();
  const label = useDomainLabel();
  const [treeLocation, setTreeLocation] = useState<string | undefined>(state?.organizationTree === id ? id : undefined);
  const [revision, setRevision] = useState(0);
  const [reveal, setReveal] = useState(0);
  const [search, setSearch] = useState('');
  const [showRelations, setShowRelations] = useState(false);
  const treeRegion = useRef<HTMLDivElement>(null);
  const focusRequested = useRef<string | undefined>(state?.focusOrganization === id ? id : undefined);
  const members = new Set(me.memberships.map((relation) => relation.organization_id));
  const duties = new Set(me.duties.map((relation) => relation.organization_id));
  const selected = id ?? me.base_id;
  const direct = members.has(selected);
  const scope = JSON.stringify([me.id, me.base_id, me.memberships, me.duties, revision]);
  const ancestry = useResource<DirectoryNode[]>(me.base_id !== EMPTY_ID ? nodePath(selected) : null, undefined, scope);
  const directory = useResource<Organization[]>(search.trim() && me.base_id !== EMPTY_ID ? '/management/directory' : null, undefined, scope);
  const relations = [...new Map([...me.memberships, ...me.duties].map((relation) => [relation.organization_id, relation])).values()];
  const title = t('navigation:pages.browseOrganizations');
  const row = ancestry.data?.at(-1);
  const showDetail = Boolean(id) && (pathname.endsWith('/members') || treeLocation !== id);
  const rosterOnly = pathname.endsWith('/members');
  const paths = ancestry.data ? [ancestry.data] : undefined;
  const refresh = () => { reload(); setRevision((value) => value + 1); };

  useEffect(() => {
    if (!id || focusRequested.current !== id || !ancestry.data) return;
    const frame = requestAnimationFrame(() => {
      const active = treeRegion.current?.querySelector<HTMLElement>('[aria-selected="true"]');
      (active ?? treeRegion.current)?.focus({ preventScroll: !reveal });
      focusRequested.current = undefined;
    });
    return () => cancelAnimationFrame(frame);
  }, [ancestry.data, id, reveal, treeLocation]);

  function openNode(next: string, keepTree = false, focusTree = keepTree) {
    setTreeLocation(keepTree ? next : undefined);
    if (focusTree) focusRequested.current = next;
    const target = treePath + '/' + next;
    if (pathname !== target) void navigate(target, { state: {
      organizationTree: keepTree ? next : undefined, focusOrganization: focusTree ? next : undefined,
    } });
  }

  function locate(next: string) {
    setSearch('');
    setShowRelations(false);
    setReveal((value) => value + 1);
    openNode(next, true);
  }

  return (
    <PageContainer title={title} onRefresh={refresh} back={id && (desktop || showDetail) ? (desktop
      ? { to: treePath }
      : { label: t('workspace.treeBack'), onClick: () => openNode(id, true) }) : undefined} breadcrumbs={[
      { title: t('navigation:pages.account'), path: '/account' },
      id ? { title, path: treePath } : { title },
      ...(id ? [{ title: row?.name ?? t('organizations.organization.details') }] : []),
    ]}>
      {me.base_id === EMPTY_ID ? (
        <Alert severity="info" action={!me.system_admin && <Button color="inherit" component={Link} to="/account/requests">
          {t('navigation:pages.personalRequests')}
        </Button>}>{t('workspace.noBase')}</Alert>
      ) : (
        <Box sx={{ display: 'grid', gridTemplateColumns: { xs: 'minmax(0, 1fr)', md: 'minmax(220px, 1fr) minmax(0, 2fr)' }, gap: 2 }}>
          <Box sx={{ display: { xs: showDetail ? 'none' : 'block', md: 'block' }, minWidth: 0,
            alignSelf: 'start', position: { md: 'sticky' }, top: 'calc(var(--page-title-height, 0px) + 16px)',
            // Scroll inside the outlined section so its edges stay visible.
            '& > section': { maxHeight: { md: 'calc(100dvh - 112px - var(--page-title-height, 0px))' },
              overflowY: { md: 'auto' }, scrollPaddingBlock: 12 },
          }}>
            <Section title={t('workspace.tree')} action={!desktop && row && id && (
              <Button size="small" variant="outlined" onClick={() => openNode(selected)}>{t('filters.openOrganization')}</Button>
            )}>
              {!!relations.length && <>
                <Button size="small" aria-expanded={relations.length > 1 ? showRelations : undefined} sx={{ alignSelf: 'flex-start' }}
                  onClick={() => relations.length === 1 ? locate(relations[0].organization_id) : setShowRelations(!showRelations)}>
                  {t('workspace.locateMine')}
                </Button>
                {showRelations && <List dense disablePadding>
                  {relations.map((relation) => <ListItem disablePadding key={relation.organization_id}>
                    <ListItemButton onClick={() => locate(relation.organization_id)}>
                      <ListItemText primary={relation.name} secondary={relation.ancestor_path}
                        sx={{ minWidth: 0, overflowWrap: 'anywhere' }} />
                    </ListItemButton>
                  </ListItem>)}
                </List>}
              </>}
              <Field label={t('workspace.treeSearch')} name="organization-search" type="search" size="small" value={search}
                onChange={(event) => setSearch(event.target.value)} helperText={t(directory.data && directory.data.length < directoryLimit
                  ? 'workspace.treeSearchComplete' : 'workspace.treeSearchScope')} />
              {search.trim() && <Resource query={directory}>{(data) => <DirectoryMatches data={data} needle={search.trim()}
                onSelect={(next) => { setSearch(''); setReveal((value) => value + 1); openNode(next); }} />}</Resource>}
              <Box ref={treeRegion} tabIndex={-1} sx={{
                overflow: { xs: 'auto', md: 'visible' }, maxHeight: { xs: '62dvh', md: 'none' },
                borderBlock: { xs: '1px solid', md: 'none' }, borderColor: 'divider', pr: 0.25,
              }}>
                <OrganizationTree key={scope} reveal={reveal} selected={selected} paths={paths}
                  onSelect={(next, _, hasChildren) => openNode(next, !desktop && hasChildren, desktop || hasChildren)}
                  describe={(node, path, duplicateName) => <>
                    <Typography variant="caption" color="text.secondary">
                      {label(node.kind)} · {path.map((item) => item.name).join(' / ')}{duplicateName && ' · ' + node.id}
                    </Typography>
                    <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 0.5 }}>
                      {members.has(node.id) && <Typography variant="caption" color="primary.main">{t('account.relations.member')}</Typography>}
                      {duties.has(node.id) && <Typography variant="caption" color="text.secondary">{t('workspace.dutySummary')}</Typography>}
                    </Stack>
                  </>} />
              </Box>
            </Section>
          </Box>
          <Stack spacing={2} sx={{ display: { xs: showDetail ? 'flex' : 'none', md: 'flex' }, minWidth: 0 }}>
            <Resource query={ancestry} loadingShape="fields">{(path) => {
              const node = path.at(-1);
              if (!node) return <RecordMissing />;
              return <>
                {!rosterOnly && <Section title={node.name} action={<StatusChip state={node.state} />}>
                  <Stack spacing={0.75} sx={{ overflowWrap: 'anywhere' }}>
                    <Typography variant="body2" color="text.secondary">{path.map((item) => item.name).join(' / ')}</Typography>
                    <Stack direction="row" useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', gap: 1 }}>
                      <Typography variant="body2">{label(node.kind)}</Typography>
                      {direct && <Typography variant="caption" color="primary.main">{t('account.relations.member')}</Typography>}
                      {duties.has(selected) && <Typography variant="caption" color="text.secondary">{t('workspace.dutySummary')}</Typography>}
                      {!direct && node.roster_open && <Button component={Link} to={treePath + '/' + selected + '/members'}>
                        {t('organizationSource.openList')}
                      </Button>}
                    </Stack>
                  </Stack>
                </Section>}
                {direct ? <Section title={t('account.roster.title', { organization: node.name })}>
                  <OrganizationRoster key={selected + ':' + revision} organization={selected} />
                </Section> : rosterOnly && <Section title={t('account.roster.title', { organization: node.name })}>
                  {node.roster_open ? <OrganizationRoster key={selected + ':' + revision} organization={selected} open />
                    : <Alert severity="info">{t('organizationSource.listLimited')}</Alert>}
                </Section>}
                {!rosterOnly && node.has_children && <OrganizationChildren key={selected + ':' + revision} parent={selected} href={(id) => treePath + '/' + id} />}
              </>;
            }}</Resource>
          </Stack>
        </Box>
      )}
    </PageContainer>
  );
}

function DirectoryMatches({ data, needle, onSelect }: { data: Organization[]; needle: string; onSelect: (id: string) => void }) {
  const { t } = useTranslation('management');
  const label = useDomainLabel();
  const byId = new Map(data.map((node) => [node.id, node]));
  const search = needle.toLocaleLowerCase();
  const matches = data.filter((node) => node.id === search || node.name.toLocaleLowerCase().includes(search));
  return matches.length ? <Stack spacing={0.5}>
    <Typography variant="body2" role="status" color="text.secondary">{t('workspace.treeSearchCount', { count: matches.length })}</Typography>
    <List dense disablePadding sx={{ maxHeight: 'min(45dvh, 19rem)', overflow: 'auto' }}>
      {matches.map((node) => {
        const path = [node.name];
        let parent = node.parent_id;
        while (parent !== EMPTY_ID && path.length <= data.length) {
          const ancestor = byId.get(parent);
          if (!ancestor) break;
          path.unshift(ancestor.name);
          parent = ancestor.parent_id;
        }
        return <ListItem key={node.id} disablePadding divider>
          <ListItemButton onClick={() => onSelect(node.id)}>
            <ListItemText primary={node.name} secondary={[
              label(node.kind), parent === EMPTY_ID ? path.join(' / ') : t('workspace.treePathIncomplete'), node.id,
            ].join(' · ')} sx={{ overflowWrap: 'anywhere' }} />
          </ListItemButton>
        </ListItem>;
      })}
    </List>
  </Stack> : <Alert severity="info">{t('workspace.treeSearchEmpty')}</Alert>;
}
