import { lazy, Suspense, useSyncExternalStore } from 'react';
import { createBrowserRouter, createRoutesFromElements, Link, matchPath, matchRoutes, Navigate, Outlet, Route, RouterProvider, useLocation } from 'react-router';
import LoginRounded from '@mui/icons-material/LoginRounded';
import SessionWarning from '../components/common/SessionWarning';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';
import { useTheme } from '@mui/material/styles';
import useMediaQuery from '@mui/material/useMediaQuery';
import { useTranslation } from 'react-i18next';
import { Failure } from '../components/common/Feedback';
import PageContainer, { PageSkeleton } from '../components/common/PageContainer';
import { pageMeta } from '../config/pageMeta';
import DashboardTheme from '../theme/dashboard/DashboardTheme';
import AccountMenu from '../layouts/AccountMenu';
import MessageButton from '../layouts/MessageButton';
import AuthLayout from '../layouts/AuthLayout';
import DashboardLayout from '../layouts/DashboardLayout';
import { dashboardNavigation } from '../layouts/navigation';
import SignIn from '../views/auth/SignIn';
import SignOut from '../views/auth/SignOut';
import NotFound from '../views/public/NotFound';
import { UnreadMessagesProvider } from '../hooks/useUnreadMessages';
import { useWorkbenchSummary } from '../hooks/useWorkbenchSummary';
import { canViewPersonnel, hasPersonnelRole, PersonnelWorkspaceContext, usePersonnelWorkspaceResource } from '../hooks/usePersonnelWorkspace';
import { UnsavedChangesProvider } from '../hooks/useUnsavedChanges';
import { PlatformSession, useDashboardIdentity, useSession, useSessionState } from './session';
import { OrganizationWorkspace, SystemWorkspace } from './workspaces';
import { loginDestination } from './loginDestination';
import { personnelSubRoutes } from './personnelRoutes';

const Overview = lazy(() => import('../views/public/Overview'));
const Manual = lazy(() => import('../views/public/Manual'));
const OrganizationPicker = lazy(() => import('./OrganizationPicker'));
const ChangePassword = lazy(() => import('../views/auth/Credentials').then(({ ChangePassword }) => ({ default: ChangePassword })));
const ConfirmEmail = lazy(() => import('../views/auth/Credentials').then(({ ConfirmEmail }) => ({ default: ConfirmEmail })));
const ManageEmail = lazy(() => import('../views/auth/Credentials').then(({ ManageEmail }) => ({ default: ManageEmail })));
const Recovery = lazy(() => import('../views/auth/Credentials').then(({ Recovery }) => ({ default: Recovery })));
const RedeemCredential = lazy(() => import('../views/auth/Credentials').then(({ RedeemCredential }) => ({ default: RedeemCredential })));
const Register = lazy(() => import('../views/auth/Register'));
const Account = lazy(() => import('../views/management/Account'));
const Personnel = lazy(() => import('../views/management/Personnel'));
const OrganizationBrowser = lazy(() => import('../views/management/OrganizationBrowser'));
const PersonalApplications = lazy(() => import('../views/management/PersonalApplications'));
const Approvals = lazy(() => import('../views/management/Approvals'));
const ActivationQueue = lazy(() => import('../views/management/ActivationQueue'));
const Messages = lazy(() => import('../views/management/Messages'));
const SystemHome = lazy(() => import('../views/management/SystemHome'));
const Organizations = lazy(() => import('../views/management/Organizations'));
const Members = lazy(() => import('../views/management/Members'));
const Duties = lazy(() => import('../views/management/Duties'));
const Applications = lazy(() => import('../views/management/Applications'));
const Audit = lazy(() => import('../views/management/Audit'));
const Legacy = lazy(() => import('./legacy'));

const publicDashboardPages = [
  { path: '/', element: <Overview /> },
  { path: 'manual', element: <Manual /> },
];

function Dashboard() {
  const { t } = useTranslation(['common', 'navigation', 'auth']);
  const theme = useTheme();
  const wide = useMediaQuery(theme.breakpoints.up('sm'));
  const { pathname, search } = useLocation();
  const state = useSessionState();
  const publicPage = matchRoutes(publicDashboardPages, pathname) !== null;
  const session = state.status === 'authenticated' ? state.session : undefined;
  const restricted = session?.me.kind === 'cross_base';
  const frame = useDashboardIdentity();
  const unreadScope = frame?.me.navigation_scope;
  const unreadRestricted = frame?.me.kind === 'cross_base';
  const organizationSummary = useWorkbenchSummary(frame?.actingOrgId ? 'organization' : null, frame?.actingOrgId);
  const systemSummary = useWorkbenchSummary(frame?.me.system_admin ? 'system' : null);
  const personnel = usePersonnelWorkspaceResource(frame?.me, pathname);
  const personnelRole = hasPersonnelRole(personnel.navigationData);
  const reviewSummary = useWorkbenchSummary(personnelRole && personnel.navigationData?.grants?.some((grant) => grant.role === 'lead' || grant.role === 'reviewer') ? 'personal' : null);
  const online = useSyncExternalStore(subscribeConnectivity, () => navigator.onLine);
  if (!publicPage && !session && state.status !== 'checking') return <RequireSession />;
  if (restricted && !publicPage && pathname !== '/account' && pathname !== '/account/applications' && pathname !== '/account/audit') {
    return <Navigate to="/account/applications?notice=restricted" replace />;
  }

  const acting = matchPath('/orgs/:actingOrgId/*', pathname)?.params.actingOrgId?.toLowerCase();
  const authorized = session?.me.duties.some((duty) => duty.organization_id === acting);
  const navigation = dashboardNavigation(frame?.me, frame?.actingOrgId, state.status === 'anonymous',
    organizationSummary.data?.counts.approvals_actionable, systemSummary.data?.counts.approvals_actionable,
    personnelRole, reviewSummary.data?.counts.personnel_actionable);
  const scope = authorized ? 'organization' : session?.me.system_admin && matchPath('/system/*', pathname) ? 'system' : undefined;
  const signIn = t('actions.signIn');
  const signInAvailable = state.status === 'anonymous' || state.status === 'unavailable';
  const layout = (
      <DashboardLayout navigation={navigation} duties={Boolean(frame?.me.duties.length)}
        actions={frame ? <><MessageButton restricted={unreadRestricted} /><AccountMenu /></> : signInAvailable && (wide ? (
          <Button href="/platform/login" variant="contained" size="small">{signIn}</Button>
        ) : (
          <Tooltip title={signIn}>
            <IconButton aria-label={signIn} href="/platform/login" size="small"><LoginRounded /></IconButton>
          </Tooltip>
        ))}>
        {!online && <Alert severity="warning">{t('feedback.offline')}</Alert>}
        {session && !publicPage && <SessionWarning />}
        {restricted && pathname === '/account/applications' && new URLSearchParams(search).get('notice') === 'restricted' &&
          <Alert severity="warning">{t('navigation:scope.restrictedLink')}</Alert>}
        <Suspense fallback={<PageSkeleton label={t('feedback.loadingPage')} scope={scope} />}>
          {!publicPage && state.status === 'checking' ? <PageSkeleton label={t('auth:session.verifying')} />
            : <Outlet key={session && !publicPage ? session.me.navigation_scope : undefined} />}
        </Suspense>
      </DashboardLayout>
  );
  return <DashboardTheme>
    <PersonnelWorkspaceContext.Provider value={personnel}>
      <UnreadMessagesProvider key={unreadScope} restricted={unreadRestricted} enabled={Boolean(unreadScope)}>{layout}</UnreadMessagesProvider>
    </PersonnelWorkspaceContext.Provider>
  </DashboardTheme>;
}

function subscribeConnectivity(listener: () => void) {
  window.addEventListener('online', listener);
  window.addEventListener('offline', listener);
  return () => {
    window.removeEventListener('online', listener);
    window.removeEventListener('offline', listener);
  };
}

function AccountPage() {
  const { t } = useTranslation('navigation');
  const { me } = useSession();
  const { search } = useLocation();
  const params = new URLSearchParams(search);
  const restricted = me.kind === 'cross_base';
  const valid = new URLSearchParams(loginDestination('/account', search).split('?')[1]);
  const invalid = params.size !== valid.size || [...params].some(([key, value]) => valid.get(key) !== value);
  if (invalid) return <PageContainer title={t('pages.account')}>
    <Alert severity="warning" action={<Button color="inherit" component={Link} to={restricted ? '/account?view=profile' : '/account'}>{t('pages.account')}</Button>}>
      {t('scope.invalidAccountLink')}
    </Alert>
  </PageContainer>;
  if (restricted && ['security', 'personnel'].includes(params.get('view') ?? '')) return <Navigate to="/account/applications?notice=restricted" replace />;
  if (params.get('view') === 'personnel' && !canViewPersonnel(me)) return <PersonnelUnavailable />;
  return <Account />;
}

function PersonnelUnavailable() {
  const { t } = useTranslation('navigation');
  return <PageContainer title={t('pages.personnel')} back={{ to: '/account' }}>
    <Alert severity="warning" action={<Button color="inherit" component={Link} to="/account">{t('pages.account')}</Button>}>
      {t('scope.personnelUnavailable')}
    </Alert>
  </PageContainer>;
}

function PersonnelRoute() {
  const { me } = useSession();
  return canViewPersonnel(me) ? <Personnel /> : <PersonnelUnavailable />;
}

function RequireSession() {
  const { t } = useTranslation(['auth', 'common']);
  const { pathname, search } = useLocation();
  const state = useSessionState();
  if (state.status === 'authenticated') return <Outlet key={state.session.me.navigation_scope} />;
  if (state.status === 'checking') return <PageSkeleton label={t('session.verifying')} />;
  if (state.status === 'unavailable') {
    return <AuthLayout title={t('session.unavailable')}>
      <Failure error={state.error} />
      <Button variant="contained" fullWidth onClick={state.retry}>{t('common:actions.retry')}</Button>
      <Button component={Link} to="/" variant="outlined" fullWidth>{t('common:actions.backToOverview')}</Button>
    </AuthLayout>;
  }

  const credentials = pathname.startsWith('/credentials/');
  const target = credentials ? '/account' : loginDestination(pathname, search);
  return (
    <AuthLayout title={t('session.signInRequired')}
      footer={<Button component={Link} to="/" variant="outlined" fullWidth>{t('common:actions.backToOverview')}</Button>}>
      {credentials && <Alert severity="info">{t('session.credentialsLinkHint')}</Alert>}
      <Button href={'/platform/login?return=' + encodeURIComponent(target)} variant="contained" fullWidth>{t('common:actions.signIn')}</Button>
    </AuthLayout>
  );
}

function PrivateCredential({ email }: { email?: boolean }) {
  const { t } = useTranslation(['auth', 'common']);
  const { me, emailCode } = useSession();
  if (me.kind === 'cross_base') return <Navigate to="/account/applications" replace />;
  if (me.system_admin) {
    return (
      <AuthLayout title={t('session.deployedCredentialsTitle')}
        footer={<Button component={Link} to="/account" variant="outlined" fullWidth>{t('common:actions.backToAccount')}</Button>}>
        <Alert severity="info">{t('session.deployedCredentialsHint')}</Alert>
      </AuthLayout>
    );
  }
  return email ? <ManageEmail email={me.email} code={emailCode} /> : <ChangePassword />;
}

function RouteFailure() {
  const { t } = useTranslation('common');
  return <AuthLayout title={t('feedback.pageFailedTitle')} showAccountMenu={false}>
    <Alert severity="error">{t('feedback.pageFailed')}</Alert>
    <Button variant="contained" onClick={() => location.reload()}>{t('actions.retry')}</Button>
    <Button variant="outlined" href="/">{t('actions.backToOverview')}</Button>
  </AuthLayout>;
}

const login = Boolean(pageMeta('login-interaction'));
const logout = Boolean(pageMeta('logout-confirmation'));
const notFound = pageMeta('page-status') === '404';
const router = login || logout || notFound ? undefined : createBrowserRouter(createRoutesFromElements(
        <>
          <Route element={<UnsavedChangesProvider><PlatformSession /></UnsavedChangesProvider>} errorElement={<RouteFailure />}>
            <Route element={<Dashboard />}>
              {publicDashboardPages.map(({ path, element }) => <Route key={path} path={path} element={element} />)}
              <Route path="account" element={<AccountPage />} />
              <Route path="account/audit" element={<Audit />} />
              <Route path="account/requests/:requestId?" element={<Approvals />} />
              <Route path="account/messages/:messageId?" element={<Messages />} />
              <Route path="account/organizations/:orgId?/members?" element={<OrganizationBrowser />} />
              <Route path="account/applications" element={<PersonalApplications />} />
              <Route path="orgs" element={<OrganizationPicker />} />
              <Route path="orgs/personnel" element={<PersonnelRoute />}>
                <Route index element={<></>} />
                {/* Keep the workspace mounted, but rank its exact pages before organization detail routes. */}
                {personnelSubRoutes.map(path => <Route key={path} path={path} element={<></>} />)}
                <Route path="*" element={<></>} />
              </Route>
              <Route path="orgs/:actingOrgId" element={<OrganizationWorkspace />}>
                <Route index element={<Organizations />} />
                <Route path="children/:childOrgId" element={<Organizations />} />
                <Route path="members/:accountId?" element={<Members />} />
                <Route path="duties" element={<Duties />} />
                <Route path="approvals" element={<Approvals />} />
                <Route path="approvals/accounts" element={<ActivationQueue />} />
                <Route path="approvals/:requestId/:side" element={<Approvals />} />
                <Route path="grants/:registrationId?">
                  <Route index element={<Applications />} />
                  <Route path="sources/:sourceId" element={<Applications />} />
                </Route>
                <Route path="audit" element={<Audit />} />
              </Route>
              <Route path="system" element={<SystemWorkspace />}>
                <Route index element={<SystemHome />} />
                <Route path="organizations/:orgId?">
                  <Route index element={<Organizations />} />
                  <Route path="members/:accountId?" element={<Members />} />
                  <Route path="duties" element={<Duties />} />
                </Route>
                <Route path="accounts/:accountId?" element={<Members />} />
                <Route path="approvals" element={<Approvals />} />
                <Route path="approvals/accounts" element={<ActivationQueue />} />
                <Route path="approvals/:requestId/:side" element={<Approvals />} />
                <Route path="registrations/:registrationId?">
                  <Route index element={<Applications />} />
                  <Route path="sources/:sourceId" element={<Applications />} />
                </Route>
                <Route path="audit" element={<Audit />} />
              </Route>
              {(['organizations', 'applications', 'approvals', 'audit'] as const).map((page) => (
                <Route key={page} path={page} element={<Legacy page={page} />} />
              ))}
            </Route>
            <Route path="register" element={<Register />} />
            <Route path="credentials/recovery" element={<Recovery />} />
            <Route path="credentials/action" element={<RedeemCredential />} />
            <Route path="credentials/email-confirm" element={<ConfirmEmail />} />
            <Route element={<RequireSession />}>
              <Route path="credentials/password" element={<PrivateCredential />} />
              <Route path="credentials/email" element={<PrivateCredential email />} />
            </Route>
          </Route>
          <Route path="*" element={<NotFound />} />
        </>
));

export default function AppRoutes() {
  const { t } = useTranslation('common');
  if (login) return <SignIn />;
  if (logout) return <SignOut />;
  if (notFound) return <NotFound />;
  return <Suspense fallback={<PageSkeleton label={t('feedback.loadingPage')} />}><RouterProvider router={router!} /></Suspense>;
}
