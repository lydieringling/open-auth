import { Resource } from '../../components/common/Feedback';
import { useAccountTime } from '../../time/useAccountTime';
import { useEffect, useState } from 'react';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link, Navigate, useSearchParams } from 'react-router';
import { memberAuditPath } from '../../api/messages';
import { useDomainLabel } from '../../i18n/useDomainLabel';
import { ApiError } from '../../api/client';
import { Failure, LoadingSkeleton } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import Section from '../../components/common/Section';
import StatusChip from '../../components/common/StatusChip';
import Field from '../../components/forms/Field';
import MutationForm, { text } from '../../components/forms/MutationForm';
import LoginAliasForm from '../../components/forms/LoginAliasForm';
import OrganizationSelect, { organizationCandidates, relationLabel } from '../../components/forms/OrganizationSelect';
import { noneOrId, option, NoteField } from '../../components/forms/managementFields';
import { useSession } from '../../router/session';
import { canViewPersonnel, personalPersonnelPath } from '../../hooks/usePersonnelWorkspace';
import useNotifications from '../../hooks/useNotifications/useNotifications';
import AccountOverview from './AccountOverview';
import Messages from './Messages';
import ProfileSection from './ProfileSection';
import { completeGuideStep } from './personalPreferences';

import { lazy, Suspense } from 'react';
const Personnel = lazy(() => import('./PersonalPersonnel'));

export default function Account() {
  const { t } = useTranslation('navigation');
  const { me } = useSession();
  const [params] = useSearchParams();
  const section = params.get('section');

  if (section === 'audit') return <Navigate to={memberAuditPath(params.get('record') ?? undefined)} replace />;
  if (me.kind === 'cross_base' && section === 'messages') {
    const title = t('pages.messages');
    return <PageContainer title={title} breadcrumbs={[{ title: t('pages.account'), path: '/account' }, { title }]} back={{ to: '/account' }}>
      <Messages embedded />
    </PageContainer>;
  }
  if (params.get('view') === 'personnel' && canViewPersonnel(me)) return <Suspense fallback={<LoadingSkeleton shape="fields" />}><Personnel /></Suspense>;
  if (params.get('view') === 'profile') return <ProfileView />;
  if (params.get('view') === 'security' && me.kind !== 'cross_base') return <SecurityView />;
  return <AccountOverview />;
}

function ProfileView() {
  const { t } = useTranslation(['management', 'navigation', 'common']);
  const { me, profile, reload: reloadSession } = useSession();
  // The protected outlet is keyed by navigation_scope. Never persist drafts across sessions.
  const [previous, setPrevious] = useState(profile.data);
  const recoverable = !(profile.error instanceof ApiError) || profile.error.status >= 500;
  const data = profile.data ?? (recoverable ? previous : undefined);
  if (data !== previous) setPrevious(data);
  const profileReady = Boolean(profile.data);
  useEffect(() => {
    if (profileReady) completeGuideStep(me.id, 'profile');
  }, [me.id, profileReady]);

  const title = t('navigation:pages.profile');
  const refresh = () => { profile.reload(); reloadSession(); };
  return <PageContainer title={title} breadcrumbs={[{ title: t('navigation:pages.account'), path: '/account' }, { title }]}
    onRefresh={refresh}>
    <Section title={t('account.identity')} action={<Stack direction="row" spacing={0.5}>
      <StatusChip state={me.state} />{me.frozen && <StatusChip state="frozen" />}
    </Stack>}>
      <Typography sx={{ overflowWrap: 'anywhere' }}>{t('account.loginName', { loginName: me.login_name })}</Typography>
      {profile.error !== undefined && <Failure error={profile.error} retry={profile.reload} />}
      {!data && profile.loading && <LoadingSkeleton shape="fields" />}
      {data && <>
        <ProfileSection profile={data} refreshing={profile.loading || Boolean(profile.error)} reloadProfile={profile.reload} />
      </>}
    </Section>
    {canViewPersonnel(me) && <Section title={t('navigation:pages.personalPersonnel')}
      action={<Button component={Link} to={personalPersonnelPath} variant="outlined">{t('account.viewPersonnel')}</Button>}>
      <Typography variant="body2" color="text.secondary">{t('account.personnelDescription')}</Typography>
    </Section>}
    {me.kind === 'cross_base' && <SelfAlias />}
  </PageContainer>;
}

function SecurityView() {
  const { t } = useTranslation(['management', 'navigation', 'auth', 'common']);
  const { me, profile, reload } = useSession();
  const { format } = useAccountTime();
  const title = t('account.security');
  return <PageContainer title={title} breadcrumbs={[{ title: t('navigation:pages.account'), path: '/account' }, { title }]} onRefresh={reload}>
    <Section title={t('account.previousLogin')}>
      <Resource query={profile}>{data => <Typography>{data.previous_login_at ? format(data.previous_login_at) : t('account.noPreviousLogin')}</Typography>}</Resource>
    </Section>
    <Section title={t('common:fields.verifiedEmail')}>
      <Typography sx={{ overflowWrap: 'anywhere' }}>{me.email || t('account.unboundEmail')}</Typography>
      {!me.system_admin && <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', gap: 1 }}>
        <Button component={Link} to="/credentials/password" variant="outlined">{t('auth:credentials.changePassword.title')}</Button>
        <Button component={Link} to="/credentials/email" variant="outlined">{t('auth:credentials.manageEmail.title')}</Button>
      </Stack>}
    </Section>
    {me.system_admin ? <Section title={t('common:fields.loginAlias')}>
      <Typography sx={{ overflowWrap: 'anywhere' }}>{me.login_alias || '—'}</Typography>
      <Typography variant="body2" color="text.secondary">{t('auth:session.deployedCredentialsHint')}</Typography>
    </Section> : <SelfAlias />}
  </PageContainer>;
}

function SelfAlias() {
  const { t } = useTranslation(['management', 'common']);
  const { me, reload } = useSession();
  const notifications = useNotifications();
  return <Section title={t('common:fields.loginAlias')}>
    <Box sx={{ maxWidth: '40rem' }}>
      <LoginAliasForm key={me.version} endpoint="/credentials/login-alias" alias={me.login_alias} version={me.version} guardUnsaved
        lookupReceipt={me.kind !== 'cross_base'} onConflict={reload}
        onSuccess={() => { reload(); notifications.show(t('account.aliasSaved'), { severity: 'success', autoHideDuration: 3000 }); }} />
    </Box>
  </Section>;
}

export function MembershipRequest({ onSuccess }: { onSuccess: (id: string) => void }) {
  const { t } = useTranslation(['management', 'common']);
  const label = useDomainLabel();
  const { me } = useSession();
  const [kind, setKind] = useState('join');
  const [source, setSource] = useState('');
  const [revision, setRevision] = useState(0);
  const member = kind === 'transfer' || kind === 'leave';
  const target = kind === 'join' || kind === 'transfer';

  return (
    <Stack spacing={2}>
      <Field label={t('fields.requestType')} select value={kind} onChange={(event) => { setKind(event.target.value); setSource(''); }}>
        {['join', 'transfer', 'leave', 'resign'].map((type) => option(type, label(type)))}
      </Field>
      <MutationForm key={kind} endpoint="/management/membership-requests" action={t('common:actions.submitApplication')} lookupReceipt
        confirm={member ? t('account.request.changeConfirm') : undefined} disabled={member && !source}
        onConflict={() => setRevision((value) => value + 1)} onSuccess={(result) => onSuccess(result.id)} fields={(data) => ({
          kind, target_org_id: noneOrId(data, 'target'), old_membership_id: noneOrId(data, 'old'),
          duty_id: noneOrId(data, 'duty'), reason: text(data, 'reason'),
        })}>
        {member && (
          <Field label={t('account.request.previousMembership')} name="old" select required value={source} onChange={(event) => setSource(event.target.value)}>
            {me.memberships.map((relation) => option(relation.id, relationLabel(relation, me.memberships)))}
          </Field>
        )}
        {target && (!member || source) && <OrganizationSelect key={source + ':' + revision} name="target" required label={t('fields.targetOrganization')}
          path={organizationCandidates(kind, member ? { membership_id: source } : undefined)} />}
        {kind === 'resign' && (
          <Field label={t('account.request.departingDuty')} name="duty" select required defaultValue="">
            {me.duties.map((relation) => option(relation.id, relationLabel(relation, me.duties)))}
          </Field>
        )}
        <NoteField />
      </MutationForm>
    </Stack>
  );
}
