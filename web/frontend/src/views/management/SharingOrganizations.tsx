import { useCallback, useId, useMemo, useState } from 'react';
import AccountTreeOutlined from '@mui/icons-material/AccountTreeOutlined';
import ExpandMoreRounded from '@mui/icons-material/ExpandMoreRounded';
import ChevronRightRounded from '@mui/icons-material/ChevronRightRounded';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Checkbox from '@mui/material/Checkbox';
import FormControlLabel from '@mui/material/FormControlLabel';
import IconButton from '@mui/material/IconButton';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { EMPTY_ID, type Organization, type StreamPolicy } from '../../api/management';
import CopyValue from '../../components/common/CopyValue';
import { Resource } from '../../components/common/Feedback';
import Field from '../../components/forms/Field';
import type { PersonnelScope } from '../../hooks/usePersonnelWorkspace';
import { ApiError, write } from '../../api/client';
import { useResource } from '../../hooks/useResource';

type ScopeNode = Omit<Organization, 'version' | 'kind'> & { kind: 'base' | 'department' | 'subdepartment' | 'group' };
interface SharingTree {
  nodes: ScopeNode[];
  directory_roots: string[];
  revision: string;
}
export interface OrganizationSelection {
  mode: 'exact' | 'subtree';
  ids: string[];
}

const limits = { exact: 256, subtree: 64 };
export function policySelection(policy: StreamPolicy | undefined, history = false): OrganizationSelection {
  const roots = history ? policy?.history_org_root_ids : policy?.org_root_ids;
  const exact = history ? policy?.history_org_ids : policy?.org_ids;
  return roots?.length ? { mode: 'subtree', ids: roots } : { mode: 'exact', ids: exact ?? [] };
}

export function selectionFields(data: FormData, name: string, history = false):
  Pick<StreamPolicy, 'org_ids' | 'org_root_ids' | 'history_org_ids' | 'history_org_root_ids'> {
  const exact = data.getAll(name + '_exact').map(String);
  const roots = data.getAll(name + '_subtree').map(String);
  const ids = exact.length ? exact : undefined;
  const rootIds = roots.length ? roots : undefined;
  return history ? { history_org_ids: ids, history_org_root_ids: rootIds } : { org_ids: ids, org_root_ids: rootIds };
}

export function useSharingTree(base: string, registration?: string, scope?: PersonnelScope, enabled = true) {
  const key = JSON.stringify({ ...scope, view: 'sharing_tree', base_id: base, registration_id: registration || undefined });
  const load = useCallback(async (path: string, signal: AbortSignal) => {
    const read = (cursor?: string) => write<SharingTree & { next_cursor?: string }>(
      'POST', path, { ...JSON.parse(key), cursor }, crypto.randomUUID(), signal);
    const { next_cursor, ...tree } = await read();
    let cursor = next_cursor;
    while (cursor) {
      const page = await read(cursor);
      if (page.revision !== tree.revision) throw new ApiError(409, 'VERSION_CONFLICT');
      tree.nodes.push(...page.nodes);
      cursor = page.next_cursor;
    }
    return tree;
  }, [key]);
  return useResource<SharingTree>(enabled && base ? '/personnel/query' : null, load, key);
}

export type SharingTreeQuery = ReturnType<typeof useSharingTree>;

function indexTree(tree: SharingTree) {
  const nodes = new Map(tree.nodes.map(node => [node.id, node]));
  const children = new Map<string, ScopeNode[]>();
  for (const node of tree.nodes) {
    const siblings = children.get(node.parent_id) ?? [];
    siblings.push(node);
    children.set(node.parent_id, siblings);
  }
  const duplicates = new Set<string>();
  for (const siblings of children.values()) {
    siblings.sort((a, b) => a.name.localeCompare(b.name));
    const names = new Map<string, string>();
    for (const node of siblings) {
      const first = names.get(node.name);
      if (first) duplicates.add(first).add(node.id);
      else names.set(node.name, node.id);
    }
  }
  function path(id: string): ScopeNode[] {
    const node = nodes.get(id);
    return node ? [...path(node.parent_id), node] : [];
  }
  return { duplicates, children, path };
}

interface ScopeProps {
  label: string;
  query: SharingTreeQuery;
  value: OrganizationSelection;
  name?: string;
  onChange?: (value: OrganizationSelection) => void;
  history?: boolean;
  directoryDefault?: string;
  intersectDirectory?: boolean;
  previous?: OrganizationSelection;
  reviewed?: string[];
  copy?: () => void;
  borderlessExpand?: boolean;
}

export default function SharingOrganizations({ query, label, value, name, ...props }: ScopeProps) {
  return <Stack spacing={1} sx={{ minWidth: 0 }}>
    {name && value.ids.map(id => <input key={id} type="hidden" name={name + '_' + value.mode} value={id} />)}
    <Resource query={query} loadingShape="fields">{tree => <ScopePicker tree={tree} label={label} value={value} name={name} {...props} />}</Resource>
  </Stack>;
}

function ScopePicker({ tree, label, value, name, onChange, history, directoryDefault, intersectDirectory, previous, reviewed, copy, borderlessExpand }: Omit<ScopeProps, 'query'> & { tree: SharingTree }) {
  const { t } = useTranslation('management');
  const id = useId();
  const { duplicates, children, path } = useMemo(() => indexTree(tree), [tree]);
  const [expanded, setExpanded] = useState(() => new Set(directoryDefault ? [directoryDefault] : tree.nodes.filter(node => node.kind === 'base').map(node => node.id)));
  const [editing, setEditing] = useState(false);
  const [overLimit, setOverLimit] = useState(false);
  const [acknowledged, setAcknowledged] = useState('');
  const scopePath = (node: string) => path(node).map(org => {
    return duplicates.has(org.id) ? org.name + ' #' + org.id.slice(-8) : org.name;
  }).join(' / ') || node;
  const selected = new Set(value.ids);
  const eligible = (node: ScopeNode) => history ? node.state !== 'draft' : node.state === 'active';
  const dynamic = value.mode === 'subtree';
  const contains = (scope: OrganizationSelection, node: ScopeNode) => scope.mode === 'subtree'
    ? path(node.id).some(parent => scope.ids.includes(parent.id))
    : scope.ids.includes(node.id);
  const effective = (scope: OrganizationSelection) => tree.nodes.filter(node => eligible(node) && contains(scope, node) &&
    (!intersectDirectory || path(node.id).some(parent => tree.directory_roots.includes(parent.id)))).map(node => node.id);
  const withDefault = (scope: OrganizationSelection): OrganizationSelection =>
    directoryDefault && !scope.ids.length ? { mode: 'subtree', ids: [directoryDefault] } : scope;
  const covered = reviewed ?? effective(withDefault(value));
  const old = previous ? effective(withDefault(previous)) : [];
  const oldIds = new Set(old);
  const coveredIds = new Set(covered);
  const added = previous ? covered.filter(node => !oldIds.has(node)) : [];
  const removed = old.filter(node => !coveredIds.has(node));

  function change(mode: OrganizationSelection['mode'], ids: string[]) {
    const unique = [...new Set(ids)].sort();
    setOverLimit(unique.length > limits[mode]);
    if (unique.length <= limits[mode]) {
      setAcknowledged('');
      onChange?.({ mode, ids: unique });
    }
  }

  const [visible, setVisible] = useState<Record<string, number>>({});
  function renderBranch(parent: string) {
    const siblings = children.get(parent) ?? [];
    const limit = visible[parent] ?? 100;
    return <Stack component="ul" spacing={0.25} sx={{ listStyle: 'none', p: 0, m: 0 }}>
      {siblings.slice(0, limit).map(node => {
        const open = expanded.has(node.id);
        const hasChildren = children.has(node.id);
        const inherited = dynamic && path(node.id).slice(0, -1).some(org => selected.has(org.id));
        const partial = !inherited && !selected.has(node.id) &&
          value.ids.some(root => path(root).slice(0, -1).some(org => org.id === node.id));
        const descendants = () => tree.nodes.filter(item => eligible(item) && path(item.id).some(org => org.id === node.id)).map(item => item.id);
        const nodeLabel = scopePath(node.id) + ' · ' + t(`sharing.scope.kinds.${node.kind}`) +
          (node.state === 'archived' ? ' · ' + t('sharing.scope.archived') : '');
        return <Box component="li" key={node.id} sx={{ minWidth: 0 }}>
          <Stack direction="row" useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', gap: 0.25 }}>
            {hasChildren ? <IconButton size="small" type="button" aria-expanded={open}
              sx={borderlessExpand ? { border: 0 } : undefined}
              aria-label={t(open ? 'sharing.scope.collapse' : 'sharing.scope.expand', { name: nodeLabel })}
              onClick={() => setExpanded(current => {
                const next = new Set(current);
                if (open) next.delete(node.id);
                else next.add(node.id);
                return next;
              })}>{open ? <ExpandMoreRounded /> : <ChevronRightRounded />}</IconButton>
              : <Box sx={{ width: 34, flexShrink: 0 }} />}
            <FormControlLabel sx={{ m: 0, minWidth: 0, flex: '1 1 12rem', overflowWrap: 'anywhere' }}
              control={<Checkbox size="small" value={node.id} checked={selected.has(node.id) || inherited} indeterminate={partial}
                slotProps={{ input: { 'aria-checked': partial ? 'mixed' : undefined } }}
                disabled={!eligible(node) || inherited} onChange={(_, checked) => {
                  const ids = value.ids.filter(root => root !== node.id && (!dynamic || !path(root).some(org => org.id === node.id)));
                  change(value.mode, checked ? [...ids, node.id] : ids);
                }} />} label={nodeLabel} />
            {!dynamic && hasChildren && eligible(node) && <Button type="button" size="small"
              onClick={() => change('exact', [...value.ids, ...descendants()])}>{t('sharing.scope.existing')}</Button>}
          </Stack>
          {hasChildren && open && <Box sx={{ ml: { xs: 0.5, sm: 2 }, pl: 0.5, borderLeft: 1, borderColor: 'divider' }}>{renderBranch(node.id)}</Box>}
        </Box>;
      })}
      {siblings.length > limit && <li><Button type="button"
        onClick={() => setVisible(current => ({ ...current, [parent]: limit + 100 }))}>
        {t('sharing.scope.more', { count: siblings.length - limit })}
      </Button></li>}
    </Stack>;
  }

  return <Stack component="section" aria-labelledby={id} spacing={1} sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
    <Typography id={id} component="h4" variant="subtitle2">{label}</Typography>
    <Typography variant="body2" color="text.secondary">
      {directoryDefault && !value.ids.length ? t('sharing.scope.baseDefault') : t('sharing.scope.counts', { selected: value.ids.length, covered: covered.length })}
      {' · '}{t(dynamic ? 'sharing.scope.subtree' : 'sharing.scope.exact')}
    </Typography>
    {dynamic && <Typography variant="body2">{t('sharing.scope.future')}</Typography>}
    {value.ids.length > 0 && <Box component="details">
      <Box component="summary" sx={{ cursor: 'pointer' }}>{t('sharing.scope.selected')}</Box>
      <Stack component="ul" spacing={0.5} sx={{ my: 0.5, pl: 2.5 }}>
        {value.ids.map(org => <Box component="li" key={org}>
          <Stack direction="row" useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap', gap: 0.5 }}>
            <Typography variant="body2">{scopePath(org)}</Typography>
            <CopyValue value={org} label={t('sharing.scope.copyId')} />
          </Stack>
        </Box>)}
      </Stack>
    </Box>}
    {covered.length > 0 && <Box component="details">
      <Box component="summary" sx={{ cursor: 'pointer' }}>{t('sharing.scope.coverage')}</Box>
      <Box component="ul" sx={{ maxHeight: '14rem', overflowY: 'auto', my: 0.5, pl: 2.5 }}>
        {covered.map(org => <li key={org}>{scopePath(org)}</li>)}
      </Box>
    </Box>}
    {(added.length > 0 || removed.length > 0) && <Box component="details">
      <Box component="summary" sx={{ cursor: 'pointer' }}>{t('sharing.scope.difference', { added: added.length, removed: removed.length })}</Box>
      <Box component="ul" sx={{ maxHeight: '14rem', overflowY: 'auto', my: 0.5, pl: 2.5 }}>
        {added.map(org => <li key={org}>+ {scopePath(org)}</li>)}
        {removed.map(org => <li key={org}>− {scopePath(org)}</li>)}
      </Box>
    </Box>}
    {onChange && <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1 }}>
      <Button type="button" variant="outlined" startIcon={<AccountTreeOutlined />} aria-expanded={editing}
        onClick={() => setEditing(!editing)}>{t('sharing.scope.choose')}</Button>
      {copy && <Button type="button" onClick={copy}>{t('sharing.scope.copySelection')}</Button>}
    </Stack>}
    {editing && onChange && <>
      {!directoryDefault && <Field select label={t('sharing.scope.mode')} value={value.mode} onChange={event => {
        if (event.target.value === 'exact') change('exact', tree.nodes.filter(node => eligible(node) && contains(value, node)).map(node => node.id));
        else change('subtree', []);
      }}>
        <MenuItem value="exact">{t('sharing.scope.exact')}</MenuItem>
        <MenuItem value="subtree">{t('sharing.scope.subtree')}</MenuItem>
      </Field>}
      {overLimit && <Alert severity="warning">{t('sharing.scope.limit', { exact: limits.exact, roots: limits.subtree })}</Alert>}
      {renderBranch(EMPTY_ID)}
    </>}
    {onChange && !directoryDefault && dynamic && value.ids.length > 0 &&
      (previous?.mode !== value.mode || value.ids.some(org => !previous.ids.includes(org))) && <FormControlLabel
      control={<Checkbox required name={name + '_confirm_dynamic_scope'} checked={acknowledged === value.ids.join(',')}
        onChange={event => setAcknowledged(event.target.checked ? value.ids.join(',') : '')} />}
      label={t('sharing.scope.confirmFuture')} />}
  </Stack>;
}
