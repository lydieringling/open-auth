import Button from '@mui/material/Button';
import Typography from '@mui/material/Typography';
import { useTranslation } from 'react-i18next';
import AuthLayout from '../../layouts/AuthLayout';

export default function NotFound() {
  const { t } = useTranslation(['public', 'common']);
  return <AuthLayout title={t('notFound.title')} showAccountMenu={false}>
    <Typography color="text.secondary">{t('notFound.description')}</Typography>
    <Button href="/" variant="contained">{t('common:actions.backToOverview')}</Button>
  </AuthLayout>;
}
