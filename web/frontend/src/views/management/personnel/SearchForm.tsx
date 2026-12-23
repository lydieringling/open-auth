import SearchRounded from '@mui/icons-material/SearchRounded';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import { useTranslation } from 'react-i18next';
import Field from '../../../components/forms/Field';
import { formText } from './model';

export default function PersonnelSearchForm({ label, initial, loading, submit }: {
  label: string; initial?: string; loading: boolean; submit: (text: string) => void;
}) {
  const { t } = useTranslation('personnel');
  return <Stack component="form" direction={{ xs: 'column', sm: 'row' }} spacing={1}
    sx={{ alignItems: { xs: 'flex-start', sm: 'flex-end' } }}
    onSubmit={event => {
      event.preventDefault();
      if (!loading) submit(formText(new FormData(event.currentTarget), 'search'));
    }}>
    <Field name="search" label={label} defaultValue={initial} />
    <Button type="submit" variant="outlined" startIcon={<SearchRounded />} disabled={loading}
      sx={{ flexShrink: 0, minHeight: 40, whiteSpace: 'nowrap' }}>{t('people.find')}</Button>
  </Stack>;
}
