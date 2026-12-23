import type { ResponseWarning } from '../../../api/client';
import { useTranslation } from 'react-i18next';
import type { CustomTypeOptions } from 'i18next';

export const factKinds = ['employment', 'staff', 'type', 'position', 'contract'] as const;
export const personnelRights = [...factKinds, 'history', 'files', 'export', 'audit'] as const;
export type FactKind = typeof factKinds[number];
export const recordFields = [
  'employment_status', 'employment_start', 'employment_until', 'staff_number', 'personnel_type',
  'position', 'contract_period', 'probation_period',
] as const;

export interface Period {
  kind: string;
  from?: string;
  until?: string;
  effective_until?: string;
}

export interface Contract {
  number: string;
  type: string;
  signed_position: string;
  previous_id?: string;
  employment_start: string;
  contract_period: Period;
  probation_period: Period;
}

export interface Fact {
  id: string;
  kind: FactKind;
  from: string;
  until?: string;
  value?: string;
  employment_id?: string;
  membership_id?: string;
  org_id?: string;
  position_id?: string;
  position_none?: boolean;
  position_code?: string;
  dictionary_version?: string;
  contract?: Contract;
  void?: boolean;
}

export interface Membership {
  membership_id: string;
  org_id: string;
  name: string;
  started_at: string;
}

export interface Appointment {
  membership_id: string;
  name?: string;
  code?: string;
  state?: 'none';
  from: string;
  until?: string;
}

export interface PersonRecord {
  source_request_id?: string;
  person_id: string;
  name: string;
  version: string;
  state: string;
  facts?: Fact[] | null;
  relations?: Membership[];
  fields: Partial<Record<typeof recordFields[number], { state: string; value: string | Appointment[] | Period | null }>>;
}

export interface Proposal {
  request_id: string;
  person_id: string;
  changes: Fact[];
  reason: string;
  basis: string;
  effective_at: string;
  expected_version: string;
  files?: string[];
  candidate_id?: string;
  exclude?: boolean;
  cancel_id?: string;
}

export interface Impact {
  conflict?: 'staff_occupied' | 'contract_occupied' | 'changed';
  warnings?: ResponseWarning[];
  before: Fact[];
  after: Fact[];
  required: string[];
  preview: string;
}

export interface PersonnelRequest {
  person_label?: string;
  applicant_label?: string;
  reviewer_label?: string;
  impact?: Impact;
  proposal: Proposal;
  applicant: string;
  reviewer?: string;
  state: string;
  version: string;
  expires_at: string;
}

export interface FileRow {
  file_id: string;
  category: string;
  name: string;
  size: number;
  sha256: string;
  revision: string;
  content_type: string;
  object_id?: string;
}

export interface Position {
  id: string;
  name: string;
  code: string;
  version: string;
}

export interface Candidate {
  id: string;
  kind: FactKind;
  state: string;
  evidence: { value?: string; assigned_name?: string };
}

export type PersonnelFilters = { search?: string; state?: string; from?: string; to?: string; as_of?: string };

// Business-day values stay on the Shanghai calendar. Adding a day here
// converts an inclusive form end date to the API's exclusive date boundary.
export function shiftDay(value: string | undefined, count: number): string {
  if (!value) return '';
  const date = new Date(value + 'T00:00:00Z');
  date.setUTCDate(date.getUTCDate() + count);
  return date.toISOString().slice(0, 10);
}

export function formText(data: FormData, name: string) {
  return String(data.get(name) ?? '').trim();
}

type PersonnelLabel = keyof CustomTypeOptions['resources']['personnel']['labels'];

export function usePersonnelLabel() {
  const { t, i18n } = useTranslation('personnel');
  return (value: string) => {
    const labels = i18n.getResourceBundle(i18n.resolvedLanguage ?? i18n.language, 'personnel').labels;
    if (!Object.hasOwn(labels, value) || value === 'unknownValue') return t('labels.unknownValue', { value });
    const key = `labels.${value as Exclude<PersonnelLabel, 'unknownValue'>}` as const;
    return t(key);
  };
}

export const responsiveRow = {
  direction: 'row' as const,
  useFlexGap: true,
  sx: { gap: 1, flexWrap: 'wrap', alignItems: 'center', minWidth: 0 },
};
