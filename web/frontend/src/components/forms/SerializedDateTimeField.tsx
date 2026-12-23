import { useLayoutEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { compareInstants, localTimeFor, resolveLocalTime, type LocalTime } from '../../time/calendar';
import { useAccountTime } from '../../time/useAccountTime';
import DateTimeField from './DateTimeField';

// Submit an RFC3339 instant from a wall-clock editor. Preserve the exact saved
// bound, including fractional seconds, until the operator changes the input.
export default function SerializedDateTimeField({ name, label, initial, required, after, future, onResolved }: {
  name: string; label: string; initial?: string; required?: boolean;
  after?: string; future?: boolean; onResolved?: (instant: string | undefined) => void;
}) {
  const { t } = useTranslation('management');
  const { zone } = useAccountTime();
  const [draft, setDraft] = useState<LocalTime>();
  const input = draft ?? (initial ? localTimeFor(new Date(initial), zone, true) : { value: '' });
  const instant = draft ? resolveLocalTime(draft, zone) : initial;
  useLayoutEffect(() => { onResolved?.(instant); }, [instant, onResolved]);
  const validationMessage = instant && after && compareInstants(instant, after) <= 0 ? t('time.afterStart')
    : instant && future && Date.parse(instant) <= Date.now() ? t('time.future') : undefined;

  return <>
    <DateTimeField name={name + '_local'} label={label} input={input} onChange={setDraft} required={required} seconds
      validationMessage={validationMessage} />
    <input type="hidden" name={name} value={instant ?? ''} />
  </>;
}
