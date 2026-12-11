import * as React from 'react';
import Box from '@mui/material/Box';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Typography from '@mui/material/Typography';
import type {} from '@mui/material/themeCssVarsAugmentation';
import { Link } from 'react-router';
import DashboardSidebarContext from './context/DashboardSidebarContext';
import { MINI_DRAWER_WIDTH } from './constants';

export interface DashboardSidebarPageItemProps {
  title: string;
  icon: React.ReactNode;
  href: string;
  action?: React.ReactNode;
  selected: boolean;
}

export default function DashboardSidebarPageItem({
  title, icon, href, action, selected,
}: DashboardSidebarPageItemProps) {
  const sidebar = React.useContext(DashboardSidebarContext);
  if (!sidebar) throw new Error('Sidebar context was used without a provider.');
  const { mini, fullyExpanded, onPageItemClick } = sidebar;

  return (
    <ListItem disablePadding sx={{ display: 'block', py: 0, px: 1, overflowX: 'hidden' }}>
      <ListItemButton component={Link} to={href} onClick={onPageItemClick}
        aria-current={selected ? 'page' : undefined} selected={selected} sx={{ height: mini ? 50 : 'auto' }}>
        <Box sx={mini ? {
          position: 'absolute', left: '50%', top: 'calc(50% - 6px)', transform: 'translate(-50%, -50%)',
        } : undefined}>
          <ListItemIcon sx={{ display: 'flex', alignItems: 'center', justifyContent: mini ? 'center' : 'auto' }}>
            {icon}
          </ListItemIcon>
          {mini && <Typography variant="caption" sx={{
            position: 'absolute', bottom: -18, left: '50%', transform: 'translateX(-50%)',
            fontSize: 10, fontWeight: 500, textAlign: 'center', whiteSpace: 'nowrap',
            overflow: 'hidden', textOverflow: 'ellipsis', maxWidth: MINI_DRAWER_WIDTH - 28,
          }}>{title}</Typography>}
        </Box>
        {!mini && <ListItemText primary={title} sx={{ whiteSpace: 'nowrap', zIndex: 1 }} />}
        {!mini && fullyExpanded && action}
      </ListItemButton>
    </ListItem>
  );
}
