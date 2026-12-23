import Autocomplete from '@mui/material/Autocomplete';
import { useTranslation } from 'react-i18next';
import Field from './Field';
import { accountTimeZone, defaultTimeZone, displayTimeZone } from '../../time/calendar';

const zones = [...new Set([defaultTimeZone, 'UTC', ...Intl.supportedValuesOf('timeZone')])];

export default function TimeZoneField({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const { t } = useTranslation('management');
  const options = zones.includes(value) ? zones : [...zones, value];
  const fallback = displayTimeZone(value);
  const unavailable = accountTimeZone(value) !== fallback;
  return (
    <Autocomplete disableClearable value={value} options={options} onChange={(_, next) => onChange(next)}
      openText={t('time.openOptions')} closeText={t('time.closeOptions')} noOptionsText={t('time.noOptions')}
      slotProps={{
        popupIndicator: {
          sx: {
            width: 32, height: 32, p: 0, border: 0, bgcolor: 'transparent',
            '&:hover': { bgcolor: 'action.hover' },
            '&:active': { bgcolor: 'action.selected' },
            '&.Mui-focusVisible': { outline: '2px solid', outlineColor: 'primary.main', outlineOffset: -2 },
          },
        },
      }}
      renderInput={(params) => <Field {...params} label={t('time.label')} error={unavailable}
        helperText={unavailable ? t('time.unsupported', { zone: value, fallback }) : undefined} />} />
  );
}
