import { useState } from 'react';
import BadgeOutlined from '@mui/icons-material/BadgeOutlined';
import IconButton from '@mui/material/IconButton';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import ListSubheader from '@mui/material/ListSubheader';
import Typography from '@mui/material/Typography';
import Tooltip from '@mui/material/Tooltip';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useDashboardIdentity } from '../router/session';
import { orgPath } from '../router/workspaceContext';
import { useDomainLabel } from '../i18n/useDomainLabel';

export function useDutyItems(close: () => void) {
  const { t } = useTranslation('navigation');
  const { me, actingOrgId } = useDashboardIdentity()!;
  const label = useDomainLabel();
  const duties = [...new Map(me.duties.map((duty) => [duty.organization_id, duty])).values()];
  if (!duties.length) return [];
  return [
    <ListSubheader key="role">{t('scope.actingOrganization')}</ListSubheader>,
    ...duties.map((duty) => (
      <MenuItem key={duty.organization_id} component={Link} to={orgPath(duty.organization_id)}
        selected={duty.organization_id === actingOrgId} onClick={close}
        sx={{ whiteSpace: 'normal', overflowWrap: 'anywhere', maxWidth: '85vw', display: 'block' }}>
        {duty.name}{duty.kind && ' · ' + label(duty.kind)}
        <Typography component="span" variant="caption" color="text.secondary" sx={{ display: 'block' }}>
          {[duty.ancestor_path, duty.name].filter(Boolean).join(' / ')}
        </Typography>
      </MenuItem>
    )),
    <MenuItem key="picker" component={Link} to="/orgs" onClick={close}>{t('pages.chooseOrganization')}</MenuItem>,
  ];
}

export default function DutyMenu() {
  const { t } = useTranslation('navigation');
  const { me, actingOrgId } = useDashboardIdentity()!;
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const items = useDutyItems(() => setAnchor(null));
  const current = me.duties.find((duty) => duty.organization_id === actingOrgId);
  const label = t('scope.quickSelect');
  if (!me.duties.length) return null;

  return <>
    <Tooltip title={current ? label + ' · ' + current.name : label}>
      <IconButton size="small" aria-label={label} aria-haspopup="menu" aria-expanded={Boolean(anchor)}
        aria-controls={anchor ? 'duty-menu' : undefined} onClick={(event) => setAnchor(event.currentTarget)}>
        <BadgeOutlined fontSize="small" />
      </IconButton>
    </Tooltip>
    <Menu id="duty-menu" anchorEl={anchor} open={Boolean(anchor)} onClose={() => setAnchor(null)}
      slotProps={{ list: { 'aria-label': label } }}>
      {items}
    </Menu>
  </>;
}
