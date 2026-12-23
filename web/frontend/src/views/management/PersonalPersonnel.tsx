import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Typography from '@mui/material/Typography';
import { Link } from 'react-router';
import { useTranslation } from 'react-i18next';
import type { CursorPage } from '../../api/management';
import { Resource } from '../../components/common/Feedback';
import PageContainer from '../../components/common/PageContainer';
import Section from '../../components/common/Section';
import { canViewPersonnel } from '../../hooks/usePersonnelWorkspace';
import { useSession } from '../../router/session';
import { usePersonnelQuery } from './personnel/api';
import type { PersonRecord } from './personnel/model';
import { RecordSummary, TimeNotes } from './personnel/Presentation';

export default function PersonalPersonnel() {
  const { t } = useTranslation(['personnel', 'navigation']);
  const { me } = useSession();
  const eligible = canViewPersonnel(me);
  const query = usePersonnelQuery<CursorPage<PersonRecord>>(undefined, 'self', {}, eligible);
  const title = t('self.title');
  return <PageContainer title={title} description={t('self.description')}
    breadcrumbs={[{ title: t('navigation:pages.account'), path: '/account' }, { title }]}
    back={{ to: '/account' }} onRefresh={query.reload}>
    {!eligible ? <Alert severity="warning">{t('self.denied')}</Alert> :
      <>
        <Section title={t('self.current')}>
          <Resource query={query} loadingShape="fields">{({ data }) => data.length
            ? <>
              {data.map(person => <RecordSummary key={person.person_id} person={person} personal />)}
              {data.every(person => person.state === 'missing') && <Alert severity="info">{t('self.missing')}</Alert>}
              <TimeNotes />
            </>
            : <Alert severity="info">{t('self.noRecord')}</Alert>}
          </Resource>
        </Section>
        <Section title={t('self.profile')}>
          <Typography variant="body2" color="text.secondary">{t('self.about')}</Typography>
          <Button component={Link} to="/account?view=profile" variant="outlined" sx={{ alignSelf: 'flex-start' }}>{t('navigation:pages.profile')}</Button>
        </Section>
      </>}
  </PageContainer>;
}
