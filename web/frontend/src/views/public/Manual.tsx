import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { documents } from '../../api/integration';
import PageContainer from '../../components/common/PageContainer';
import Section from '../../components/common/Section';

const sections = {
  identity: { page: 'manualIdentity', paragraphs: ['manual.identity.summary', 'manual.identity.rules', 'manual.identity.time', 'manual.identity.notifications'] },
  organization: { page: 'manualOrganization', paragraphs: ['manual.organization.summary', 'manual.organization.rules', 'manual.organization.positions', 'manual.organization.hireDate'] },
  applications: { page: 'manualApplications', paragraphs: ['manual.applications.summary', 'manual.applications.rules'] },
  integration: { page: 'manualIntegration', paragraphs: ['manual.integration.summary', 'manual.integration.rules'] },
} as const;

type Topic = keyof typeof sections;

export default function Manual({ topic }: { topic?: Topic }) {
  const { t } = useTranslation(['public', 'navigation']);
  const home = { title: t('navigation:pages.manual'), path: '/manual' };
  const title = topic ? t(`navigation:pages.${sections[topic].page}`) : home.title;
  return (
    <PageContainer title={title} breadcrumbs={topic ? [home, { title }] : [{ title }]}>
      <Stack spacing={2} sx={{ maxWidth: '60rem' }}>
        {topic ? (
          <>
            {sections[topic].paragraphs.map((section) => <Typography key={section} component="p">
              {t(section)}
            </Typography>)}
            {topic === 'integration' && <Stack direction="row" useFlexGap sx={{ gap: 1, flexWrap: 'wrap' }}>
              <Button component={Link} to={documents.guide.route} variant="outlined">{t('navigation:pages.guide')}</Button>
              <Button component={Link} to={documents.protocol.route} variant="outlined">{t('navigation:pages.protocol')}</Button>
            </Stack>}
          </>
        ) : (Object.keys(sections) as Topic[]).map((id) => (
          <Section key={id} title={t(`navigation:pages.${sections[id].page}`)}>
            <Typography component="p">{t(sections[id].paragraphs[0])}</Typography>
            <Button component={Link} to={'/manual/' + id} sx={{ alignSelf: 'flex-start' }}>
              {t(`navigation:pages.${sections[id].page}`)}
            </Button>
          </Section>
        ))}
      </Stack>
    </PageContainer>
  );
}
