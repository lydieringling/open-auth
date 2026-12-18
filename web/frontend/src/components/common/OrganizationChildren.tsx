import { type ReactNode } from 'react';
import ChevronRightRounded from '@mui/icons-material/ChevronRightRounded';
import CursorControls from './CursorControls';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import type { DirectoryNode } from '../../api/management';
import { useCursorPage } from '../../hooks/useCursorPage';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { Resource } from './Feedback';
import Section from './Section';

export default function OrganizationChildren({ parent, href, action, system = false }: {
  parent: string;
  href: (id: string) => string;
  action?: ReactNode;
  system?: boolean;
}) {
  const { t } = useTranslation(['management', 'common']);
  const label = useDomainLabel();
  const query = useCursorPage<DirectoryNode>('/management/' + (system ? 'system-organizations' : 'directory') +
    '/children?parent_id=' + encodeURIComponent(parent));

  return (
    <Section title={t('workspace.directChildren')} action={action}>
      <Resource query={query}>{({ data }) => data.length ? (
          <List key={query.pageKey} disablePadding dense sx={{ maxHeight: '18rem', overflowY: 'auto', borderBlock: '1px solid', borderColor: 'divider',
            '& > li:last-child': { borderBottom: 0 } }}>
            {data.map((node) => <ListItem key={node.id} disablePadding divider>
              <ListItemButton component={Link} to={href(node.id)} sx={{ px: 1, gap: 1 }}>
                <ListItemText primary={node.name} secondary={label(node.kind)} sx={{ minWidth: 0, overflowWrap: 'anywhere' }} />
                <ChevronRightRounded fontSize="small" color="action" />
              </ListItemButton>
            </ListItem>)}
          </List>
      ) : <Typography variant="body2" color="text.secondary">{t('workspace.noChildren')}</Typography>}</Resource>
      <CursorControls {...query} />
    </Section>
  );
}
