export const defaultTimeZone = 'Asia/Shanghai';

export function accountTimeZone(zone?: string) {
  return !zone || zone === 'Etc/GMT-8' ? defaultTimeZone : zone;
}

export function displayTimeZone(preference?: string) {
  const zone = accountTimeZone(preference);
  try {
    new Intl.DateTimeFormat('en', { timeZone: zone });
    return zone;
  } catch (error) {
    if (!(error instanceof RangeError)) throw error;
    return defaultTimeZone;
  }
}

export interface LocalTime {
  value: string;
  instant?: string;
}

export function localTimeFor(instant: Date, timeZone: string, seconds = false): LocalTime {
  const parts = Object.fromEntries(new Intl.DateTimeFormat('en-GB', {
    timeZone, calendar: 'iso8601', numberingSystem: 'latn', hourCycle: 'h23',
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit',
  }).formatToParts(instant).map(({ type, value }) => [type, value]));
  const value = `${parts.year.padStart(4, '0')}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}` + (seconds ? `:${parts.second}` : '');
  const rounded = new Date(instant.getTime() - instant.getUTCMilliseconds() - (seconds ? 0 : Number(parts.second) * 1000));
  return { value, instant: rounded.toISOString() };
}

function wallClock(formatter: Intl.DateTimeFormat, instant: number) {
  const parts = Object.fromEntries(formatter.formatToParts(instant).map(({ type, value }) => [type, value]));
  return Date.parse(`${parts.year.padStart(4, '0')}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}:${parts.second}Z`);
}

export function localTimeOptions(value: string, timeZone: string) {
  if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d(:\d\d)?$/.test(value)) return [];
  const requested = Date.parse(value + 'Z');
  if (!Number.isFinite(requested)) return [];
  const normalized = new Date(requested).toISOString();
  if (!normalized.startsWith(value) || Number(value.slice(0, 4)) < 1000) return [];
  const formatter = new Intl.DateTimeFormat('en-GB', {
    timeZone, calendar: 'iso8601', numberingSystem: 'latn', hourCycle: 'h23',
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit',
  });
  const possible = new Set<number>();
  // Sample the offsets on both sides of nearby IANA transitions and verify
  // each candidate by round-tripping its wall clock.
  for (let hour = -36; hour <= 36; hour += 6) {
    const sample = requested + hour * 3_600_000;
    const candidate = requested - (wallClock(formatter, sample) - sample);
    if (wallClock(formatter, candidate) === requested) possible.add(candidate);
  }
  return [...possible].sort((a, b) => a - b).map((instant) => new Date(instant).toISOString());
}

export function resolveLocalTime(input: LocalTime, timeZone: string) {
  const options = localTimeOptions(input.value, timeZone);
  if (options.length === 1) return options[0];
  return options.find((instant) => instant === input.instant);
}

export function compareInstants(a: string, b: string) {
  const milliseconds = Date.parse(a) - Date.parse(b);
  if (milliseconds) return milliseconds;
  // Date.parse retains milliseconds. Compare the remaining fractional digits
  // for equal milliseconds, including values written with an explicit offset.
  const fraction = (value: string) => (value.match(/\.(\d+)(?:Z|[+-]\d\d:\d\d)$/)?.[1] ?? '').padEnd(9, '0').slice(3, 9);
  return fraction(a).localeCompare(fraction(b));
}
