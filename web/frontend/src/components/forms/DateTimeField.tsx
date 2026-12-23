import { useLayoutEffect, useRef } from 'react';
import Stack from '@mui/material/Stack';
import { useTranslation } from 'react-i18next';
import { localTimeOptions, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';
import Field from './Field';
import { option } from './managementFields';

export default function DateTimeField({ name, label, input, onChange, required, seconds = false, validationMessage }: {
  name: string; label: string; input: LocalTime; onChange: (value: LocalTime) => void; required?: boolean; seconds?: boolean;
  validationMessage?: string;
}) {
  const { t } = useTranslation('management');
  const { zone, format } = useAccountTime();
  const options = localTimeOptions(input.value, zone);
  const unavailable = input.value !== '' && options.length === 0;
  const ambiguous = options.length > 1 && !options.includes(input.instant ?? '');
  const validity = unavailable ? t('time.gap', { zone }) : ambiguous ? t('time.chooseOffset') : validationMessage ?? '';
  const field = useRef<HTMLInputElement>(null);
  useLayoutEffect(() => { field.current?.setCustomValidity(validity); }, [validity]);
  return (
    <Stack spacing={1}>
      <Field name={name} label={label} type="datetime-local" value={input.value} required={required} error={unavailable || Boolean(validationMessage)}
        inputRef={field} slotProps={{ htmlInput: { step: seconds ? 1 : 60 } }}
        onChange={(event) => onChange({ value: event.target.value })}
        helperText={unavailable ? t('time.gap', { zone }) : validationMessage ?? t('time.inputZone', { zone })} />
      {options.length > 1 && <Field select required label={t('time.chooseOffset')} value={options.includes(input.instant ?? '') ? input.instant : ''}
        onChange={(event) => onChange({ ...input, instant: event.target.value })}>
        {options.map((instant) => option(instant, format(instant)))}
      </Field>}
    </Stack>
  );
}
