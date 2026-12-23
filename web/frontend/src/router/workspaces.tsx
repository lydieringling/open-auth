import Alert from '@mui/material/Alert';
import { useTranslation } from 'react-i18next';
import { Outlet, useParams } from 'react-router';
import { EMPTY_ID } from '../api/management';
import PageContainer from '../components/common/PageContainer';
import DialogsProvider from '../hooks/useDialogs/DialogsProvider';
import { useSession } from './session';
import { orgPath, WorkspaceContext } from './workspaceContext';

export function ScopeUnavailable({ organization = false }: { organization?: boolean }) {
  const { t } = useTranslation('navigation');
  const { me } = useSession();
  const destination = organization && me.duties.length ? '/orgs' : '/account';
  return (
    <PageContainer title={t('scope.unavailable')} back={{ to: destination }}>
      <Alert severity="warning">
        {t(organization ? 'scope.noDuty' : 'scope.systemOnly')}
      </Alert>
    </PageContainer>
  );
}

export function OrganizationWorkspace() {
  const { me } = useSession();
  const { actingOrgId } = useParams();
  const duty = me.duties.find((relation) => relation.organization_id === actingOrgId?.toLowerCase());
  if (!duty) return <ScopeUnavailable organization />;
  return (
    <WorkspaceContext.Provider value={{ kind: 'organization', root: orgPath(duty.organization_id), actingOrgId: duty.organization_id, name: duty.name }}>
      <DialogsProvider key={duty.organization_id}><Outlet /></DialogsProvider>
    </WorkspaceContext.Provider>
  );
}

export function SystemWorkspace() {
  const { me } = useSession();
  if (!me.system_admin) return <ScopeUnavailable />;
  return (
    <WorkspaceContext.Provider value={{ kind: 'system', root: '/system', actingOrgId: EMPTY_ID }}>
      <DialogsProvider><Outlet /></DialogsProvider>
    </WorkspaceContext.Provider>
  );
}
