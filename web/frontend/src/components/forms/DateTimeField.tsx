import Stack from '@mui/material/Stack';
import { useTranslation } from 'react-i18next';
import { localTimeOptions, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';
import Field from './Field';
import { option } from './managementFields';

export default function DateTimeField({ name, label, input, onChange, required }: {
  name: string; label: string; input: LocalTime; onChange: (value: LocalTime) => void; required?: boolean;
}) {
  const { t } = useTranslation('management');
  const { zone, format } = useAccountTime();
  const options = localTimeOptions(input.value, zone);
  const unavailable = input.value !== '' && options.length === 0;
  return (
    <Stack spacing={1}>
      <Field name={name} label={label} type="datetime-local" value={input.value} required={required} error={unavailable}
        onChange={(event) => onChange({ value: event.target.value })}
        helperText={unavailable ? t('time.gap', { zone }) : t('time.inputZone', { zone })} />
      {options.length > 1 && <Field select required label={t('time.chooseOffset')} value={options.includes(input.instant ?? '') ? input.instant : ''}
        onChange={(event) => onChange({ ...input, instant: event.target.value })}>
        {options.map((instant) => option(instant, format(instant)))}
      </Field>}
    </Stack>
  );
}
