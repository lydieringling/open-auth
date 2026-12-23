import type { ReactNode } from 'react';
import HomeRounded from '@mui/icons-material/HomeRounded';
import LayersRounded from '@mui/icons-material/LayersRounded';
import ArticleRounded from '@mui/icons-material/ArticleRounded';
import PersonAddRounded from '@mui/icons-material/PersonAddRounded';
import AccountCircleRounded from '@mui/icons-material/AccountCircleRounded';
import FactCheckRounded from '@mui/icons-material/FactCheckRounded';
import AccountTreeRounded from '@mui/icons-material/AccountTreeRounded';
import AppsRounded from '@mui/icons-material/AppsRounded';
import ReceiptLongOutlined from '@mui/icons-material/ReceiptLongOutlined';
import GroupOutlined from '@mui/icons-material/GroupOutlined';
import BadgeOutlined from '@mui/icons-material/BadgeOutlined';
import AdminPanelSettingsOutlined from '@mui/icons-material/AdminPanelSettingsOutlined';
import AssignmentIndOutlined from '@mui/icons-material/AssignmentIndOutlined';
import type { Me } from '../api/management';
import { personnelPath } from '../hooks/usePersonnelWorkspace';
import { orgPath } from '../router/workspaceContext';

interface NavigationItem {
  titleKey: (typeof pageKeys)[keyof typeof pageKeys];
  path: string;
  icon: ReactNode;
  count?: number;
}

export interface NavigationGroup {
  id: 'public' | 'personal' | 'organization' | 'system';
  items: NavigationItem[];
}

const pageKeys = {
  '/': 'pages.overview',
  '/manual': 'pages.manual',
  '/register': 'pages.register',
  '/account': 'pages.personalOverview',
  '/account?view=profile': 'pages.profile',
  '/account?view=security': 'pages.security',
  '/account/messages': 'pages.messages',
  '/account/audit': 'pages.personalAudit',
  '/account/requests': 'pages.personalRequests',
  '/account/organizations': 'pages.browseOrganizations',
  '/account/applications': 'pages.personalApplications',
  '/orgs': 'pages.chooseOrganization',
  '/orgs/personnel': 'pages.personnel',
  '/system': 'pages.systemOverview',
  '/system/organizations': 'pages.organizations',
  '/system/accounts': 'pages.accounts',
  '/system/registrations': 'pages.registrations',
  '/system/approvals': 'pages.approvals',
  '/system/audit': 'pages.audit',
  orgOverview: 'pages.orgOverview',
  members: 'pages.members',
  duties: 'pages.duties',
  grants: 'pages.grants',
} as const;

function item(path: keyof typeof pageKeys, icon: ReactNode): NavigationItem {
  return { path, titleKey: pageKeys[path], icon };
}

const publicItems = [
  item('/', <HomeRounded />),
  item('/manual', <LayersRounded />),
];

export function dashboardNavigation(me: Me | undefined, actingOrgId: string | undefined, showRegister: boolean,
  organizationCount?: number, systemCount?: number, personnelRole = false, personnelCount?: number): NavigationGroup[] {
  const navigation: NavigationGroup[] = [{
    id: 'public',
    items: showRegister ? [...publicItems, item('/register', <PersonAddRounded />)] : publicItems,
  }];
  if (!me) return navigation;

  navigation.push({
    id: 'personal',
    items: [
      ...(me.kind === 'cross_base' ? [] : [item('/account', <HomeRounded />)]),
      item('/account?view=profile', <AccountCircleRounded />),
      ...(me.kind === 'cross_base' ? [] : [item('/account?view=security', <AdminPanelSettingsOutlined />)]),
      ...(me.kind === 'standard' && !me.system_admin ? [item('/account/organizations', <AccountTreeRounded />)] : []),
      ...(!me.system_admin ? [item('/account/applications', <AppsRounded />)] : []),
      ...(me.kind === 'standard' ? [item('/account/requests', <FactCheckRounded />)] : []),
      { ...item('/account/messages', <ArticleRounded />), path: me.kind === 'cross_base' ? '/account?section=messages' : '/account/messages' },
      item('/account/audit', <ReceiptLongOutlined />),
    ],
  });
  if (me.duties.length || personnelRole) {
    const root = actingOrgId && orgPath(actingOrgId);
    navigation.push({
      id: 'organization',
      items: [...(root ? [
        { path: root, titleKey: pageKeys.orgOverview, icon: <HomeRounded /> },
        { path: root + '/members', titleKey: pageKeys.members, icon: <GroupOutlined /> },
        { path: root + '/duties', titleKey: pageKeys.duties, icon: <BadgeOutlined /> },
        { path: root + '/approvals', titleKey: pageKeys['/system/approvals'], icon: <FactCheckRounded />, count: organizationCount },
        { path: root + '/grants', titleKey: pageKeys.grants, icon: <AppsRounded /> },
      ] : []),
        ...(personnelRole ? [{ ...item(personnelPath, <AssignmentIndOutlined />), count: personnelCount }] : []),
        ...(root ? [{ path: root + '/audit', titleKey: pageKeys['/system/audit'], icon: <ReceiptLongOutlined /> }] : []),
        ...(me.duties.length ? [item('/orgs', <AccountTreeRounded />)] : []),
      ],
    });
  }
  if (me.system_admin) {
    navigation.push({
      id: 'system',
      items: [
        item('/system', <HomeRounded />),
        item('/system/organizations', <AccountTreeRounded />),
        item('/system/accounts', <GroupOutlined />),
        item('/system/registrations', <AppsRounded />),
        { ...item('/system/approvals', <FactCheckRounded />), count: systemCount },
        item('/system/audit', <ReceiptLongOutlined />),
      ],
    });
  }
  return navigation;
}
