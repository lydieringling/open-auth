export const defaultTimeZone = 'Asia/Shanghai';

export function accountTimeZone(zone?: string) {
  return !zone || zone === 'Etc/GMT-8' ? defaultTimeZone : zone;
}

export interface LocalTime {
  value: string;
  instant?: string;
}

export function localTimeFor(instant: Date, timeZone: string): LocalTime {
  const parts = Object.fromEntries(new Intl.DateTimeFormat('en-GB', {
    timeZone, calendar: 'iso8601', numberingSystem: 'latn', hourCycle: 'h23',
    year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
  }).formatToParts(instant).map(({ type, value }) => [type, value]));
  return { value: `${parts.year}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}`, instant: instant.toISOString() };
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
  const key = (value: string) => value.replace(/(\.\d+)?Z$/, (_, fraction = '') =>
    '.' + fraction.slice(1).padEnd(9, '0') + 'Z');
  return key(a).localeCompare(key(b));
}
