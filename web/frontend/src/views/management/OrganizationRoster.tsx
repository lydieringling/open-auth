import { useEffect, useEffectEvent, useRef, useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableContainer from '@mui/material/TableContainer';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import Typography from '@mui/material/Typography';
import useMediaQuery from '@mui/material/useMediaQuery';
import type { Theme } from '@mui/material/styles';
import { useTranslation } from 'react-i18next';
import { ApiError } from '../../api/client';
import type { RosterMember } from '../../api/management';
import CursorControls from '../../components/common/CursorControls';
import { Resource } from '../../components/common/Feedback';
import StatusChip from '../../components/common/StatusChip';
import { UserName } from '../../components/common/UserAvatar';
import Field from '../../components/forms/Field';
import { option } from '../../components/forms/managementFields';
import { useCursorPage } from '../../hooks/useCursorPage';

type DisplayMember = Pick<RosterMember, 'display_name'> & Partial<RosterMember>;

export default function OrganizationRoster({ organization, open = false }: { organization: string; open?: boolean }) {
  const { t, i18n } = useTranslation(['management', 'common']);
  const [search, setSearch] = useState('');
  const [sortByName, setSortByName] = useState(false);
  const list = useRef<HTMLDivElement>(null);
  const compact = useMediaQuery((theme: Theme) => theme.breakpoints.down('sm'));
  const path = open ? '/management/directory/' + organization + '/open-members'
    : '/management/me/organizations/' + organization + '/members';
  const query = useCursorPage<DisplayMember>(path);
  const reload = useEffectEvent(query.reload);
  useEffect(() => {
    const refresh = () => { if (!document.hidden) reload(); };
    window.addEventListener('focus', refresh);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      window.removeEventListener('focus', refresh);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, []);

  const status = query.error instanceof ApiError ? query.error.status : undefined;
  if (status === 403) return <Alert severity="info">{t('organizationSource.listLimited')}</Alert>;
  if (status === 400 && query.first) return <Alert severity="warning"
    action={<Button color="inherit" onClick={query.first}>{t('organizationSource.rosterFirstPage')}</Button>}>
    {t('organizationSource.rosterCursorExpired')}
  </Alert>;

  const page = (change: () => void) => () => {
    list.current?.focus({ preventScroll: true });
    change();
  };
  const language = i18n.resolvedLanguage ?? i18n.language;
  const needle = search.trim().toLocaleLowerCase(language);
  return <Stack ref={list} tabIndex={-1} spacing={1.5}>
    <Resource query={query} loadingShape="fields">{({ data }) => {
      const matches = data.filter(({ display_name }) => display_name.toLocaleLowerCase(language).includes(needle));
      if (sortByName) matches.sort((a, b) => a.display_name.localeCompare(b.display_name, language));
      return <>
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1}>
          <Field name="member-search" label={t('account.roster.searchPage')} size="small" type="search"
            value={search} onChange={(event) => setSearch(event.target.value)} />
          <Field name="member-sort" label={t('account.roster.sortPage')} select size="small"
            value={sortByName ? 'name' : 'default'} onChange={(event) => setSortByName(event.target.value === 'name')}>
            {option('default', t('account.roster.sortOriginal'))}{option('name', t('account.roster.sortName'))}
          </Field>
        </Stack>
        <Typography variant="body2" color="text.secondary" role="status">
          {t('account.roster.pageCount', { total: data.length, count: matches.length })}
        </Typography>
        {matches.length === 0 ? <Alert severity="info">{t(data.length ? 'account.roster.noMatch' : 'account.roster.empty')}</Alert> :
          (compact || open ? <Stack component="ul" spacing={1} sx={{ m: 0, p: 0, listStyle: 'none' }}>
            {matches.map((member, index) => <Box key={member.id ?? index} component="li" sx={{
              p: 1.25, border: 1, borderColor: 'divider', borderRadius: 1, overflowWrap: 'anywhere',
            }}>
              <Stack direction="row" useFlexGap sx={{ alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 0.5 }}>
                <Typography sx={{ fontWeight: 600, minWidth: 0, maxWidth: '100%' }}><UserName user={member} /></Typography>
                {!open && member.state && <StatusChip state={member.state} />}
              </Stack>
              {!open && <Typography variant="body2" color="text.secondary">{t('account.roster.verifiedEmail')} · {member.email || '—'}</Typography>}
            </Box>)}
          </Stack> : <TableContainer sx={{ maxHeight: 'min(55dvh, 28rem)' }}>
            <Table size="small" stickyHeader sx={{ tableLayout: 'fixed', '& th, & td': { px: 1.25, overflowWrap: 'anywhere' } }}>
              <TableHead><TableRow>
                <TableCell scope="col" sx={{ width: '34%' }}>{t('organizations.columns.member')}</TableCell>
                <TableCell scope="col">{t('account.roster.verifiedEmail')}</TableCell>
                <TableCell scope="col" align="right" sx={{ width: '5.25rem' }}>{t('fields.state')}</TableCell>
              </TableRow></TableHead>
              <TableBody>{matches.map((member) => <TableRow key={member.id}>
                <TableCell component="th" scope="row"><UserName user={member} /></TableCell>
                <TableCell>{member.email || '—'}</TableCell>
                <TableCell align="right">{member.state && <StatusChip state={member.state} />}</TableCell>
              </TableRow>)}</TableBody>
            </Table>
          </TableContainer>)}
      </>;
    }}</Resource>
    <CursorControls loading={query.loading} previous={query.previous && page(query.previous)} next={query.next && page(query.next)} />
  </Stack>;
}
