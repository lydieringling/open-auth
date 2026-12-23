import type { Organization } from '../../../api/management';
import type { PersonnelGrant, PersonnelScope } from '../../../hooks/usePersonnelWorkspace';
import type { PersonnelActions } from './api';

export type PersonnelRole = 'duty' | 'lead' | 'editor' | 'reviewer';
export type PersonnelTab = 'people' | 'requests' | 'tasks' | 'grants' | 'confirmation' | 'audit';

export type PeoplePage = { tab: 'people'; mode: 'list' }
  | { tab: 'people'; mode: 'detail' | 'history' | 'change' | 'position'; id: string; asOf?: string; revision?: string };
export type RequestsPage = { tab: 'requests' | 'tasks'; mode: 'list' }
  | { tab: 'requests' | 'tasks'; mode: 'detail' | 'review' | 'withdraw' | 'cancel'; id: string };
export type GrantsPage = { tab: 'grants'; mode: 'list' | 'issue' | 'current' }
  | { tab: 'grants'; mode: 'revoke' | 'pause'; id: string };
export type ConfirmationPage = { tab: 'confirmation'; mode: 'list' | 'confirm' };
export type PersonnelPage = PeoplePage | RequestsPage | GrantsPage | ConfirmationPage | { tab: 'audit'; mode: 'list' };

export interface PersonnelPanelProps {
  scope: PersonnelScope;
  grant?: PersonnelGrant;
  role: PersonnelRole;
  fields: string[];
  organizations: Organization[];
  refresh: number;
  actions: PersonnelActions;
  setDirty: (dirty: boolean) => void;
  onPermissionLost: (error: unknown) => void;
  openPage: (page: PersonnelPage) => void;
  completePage: (page: PersonnelPage) => void;
}
