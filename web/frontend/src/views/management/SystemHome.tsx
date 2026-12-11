import AccountTreeRounded from '@mui/icons-material/AccountTreeRounded';
import AppsRounded from '@mui/icons-material/AppsRounded';
import FactCheckRounded from '@mui/icons-material/FactCheckRounded';
import GroupOutlined from '@mui/icons-material/GroupOutlined';
import ReceiptLongOutlined from '@mui/icons-material/ReceiptLongOutlined';
import Button from '@mui/material/Button';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemText from '@mui/material/ListItemText';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { EMPTY_ID, scoped, type AuditEntry, type CursorPage } from '../../api/management';
import { Resource } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import Section from '../../components/common/Section';
import WorkbenchMetrics from '../../components/common/WorkbenchMetrics';
import WorkspaceLinks from '../../components/common/WorkspaceLinks';
import { useWorkbenchSummary } from '../../hooks/useWorkbenchSummary';
import { useResource } from '../../hooks/useResource';
import { useActivityActionLabel } from '../../i18n/useMessageLabel';
import { useAccountTime } from '../../time/useAccountTime';

export default function SystemHome() {
  const { t } = useTranslation(['navigation', 'management']);
  const title = t('pages.systemOverview');
  const summary = useWorkbenchSummary('system');
  const counts = summary.data?.counts;
  const audit = useResource<CursorPage<AuditEntry>>(scoped('audit', EMPTY_ID, { limit: '3' }));
  const label = useActivityActionLabel();
  const { format } = useAccountTime();
  return (
    <PageContainer title={title} breadcrumbs={[{ title: t('pages.system') }, { title }]}
      onRefresh={() => { summary.reload(); audit.reload(); }}>
      <WorkbenchMetrics items={[
        { title: t('entry.actionableApprovals'), value: counts?.approvals_actionable, to: '/system/approvals' },
        { title: t('entry.actionableActivations'), value: counts?.activations_actionable, to: '/system/approvals/accounts' },
        { title: t('entry.activeOrganizations'), value: counts?.organizations_active, to: '/system/organizations' },
        { title: t('entry.activeAccounts'), value: counts?.accounts_active, to: '/system/accounts' },
      ]} />
      <WorkspaceLinks items={[
        { title: t('pages.organizations'), description: t('entry.systemOrganizations'), path: '/system/organizations', icon: <AccountTreeRounded fontSize="small" /> },
        { title: t('pages.accounts'), description: t('entry.systemAccounts'), path: '/system/accounts', icon: <GroupOutlined fontSize="small" /> },
        { title: t('pages.registrations'), description: t('entry.systemRegistrations'), path: '/system/registrations', icon: <AppsRounded fontSize="small" /> },
        { title: t('pages.approvals'), description: t('entry.systemApprovals'), path: '/system/approvals', icon: <FactCheckRounded fontSize="small" /> },
        { title: t('pages.audit'), description: t('entry.systemAudit'), path: '/system/audit', icon: <ReceiptLongOutlined fontSize="small" /> },
      ]} />
      <Section title={t('entry.recentSystemAudit')} action={<Button component={Link} to="/system/audit">{t('pages.audit')}</Button>}>
        <Resource query={audit}>{({ data }) => data?.length ? <List dense disablePadding>
          {data.map((row) => <ListItem key={row.id} disableGutters divider>
            <ListItemText primary={label(row.action)} secondary={[format(row.occurred_at), t(`management:audit.outcomes.${row.outcome}`)].join(' · ')}
              sx={{ overflowWrap: 'anywhere' }} />
          </ListItem>)}
        </List> : <Typography color="text.secondary" variant="body2">{t('entry.noSystemAudit')}</Typography>}</Resource>
      </Section>
    </PageContainer>
  );
}
