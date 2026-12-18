import { useId, useRef, useState } from 'react';
import EditOutlined from '@mui/icons-material/EditOutlined';
import Alert from '@mui/material/Alert';
import UserAvatar from '../../components/common/UserAvatar';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import ButtonBase from '@mui/material/ButtonBase';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import { useTranslation } from 'react-i18next';
import { ApiError, avatarMutation, get } from '../../api/client';
import type { Profile, Result } from '../../api/management';
import { Failure } from '../../components/common/Feedback';
import Field from '../../components/forms/Field';
import MutationForm from '../../components/forms/MutationForm';
import TimeZoneField from '../../components/forms/TimeZoneField';
import { useUnsavedChanges } from '../../hooks/useUnsavedChanges';
import useNotifications from '../../hooks/useNotifications/useNotifications';
import { useSession } from '../../router/session';
import { accountTimeZone } from '../../time/calendar';

export default function ProfileSection({ profile, refreshing, reloadProfile }: {
  profile: Profile;
  refreshing: boolean;
  reloadProfile: () => void;
}) {
  const { t } = useTranslation(['management', 'common']);
  const { me, reload: reloadSession, savedTimeZone } = useSession();
  const lookupReceipt = me.kind !== 'cross_base';
  const notifications = useNotifications();
  const [draft, setDraft] = useState<{ version?: string; name?: string; phone?: string; employee?: string; zone?: string }>({});
  const [submittedVersion, setSubmittedVersion] = useState<string>();
  const input = useRef<HTMLInputElement>(null);
  const menuId = useId();
  const [anchor, setAnchor] = useState<HTMLButtonElement | null>(null);
  const pending = useRef<{ file?: File; key: string; version: string } | null>(null);
  const inFlight = useRef(false);
  const [uploading, setUploading] = useState(false);
  const [avatarError, setAvatarError] = useState<unknown>();
  const [uncertainAvatar, setUncertainAvatar] = useState(false);
  const name = draft.name ?? profile.display_name;
  const employee = draft.employee ?? profile.employee_number ?? '';
  const phone = draft.phone ?? profile.phone ?? '';
  const zone = draft.zone ?? accountTimeZone(profile.time_zone);
  const displayName = name.trim();
  const contactPhone = phone.trim();
  const zoneChanged = zone !== accountTimeZone(profile.time_zone);
  const employeeChanged = employee.trim() !== (profile.employee_number ?? '');
  const changed = employeeChanged || displayName !== profile.display_name.trim() || contactPhone !== (profile.phone ?? '').trim() || zoneChanged;
  const conflict = changed && draft.version !== undefined && draft.version !== profile.version;
  function edit(field: 'name' | 'phone' | 'employee' | 'zone', value: string, original: string) {
    setDraft((current) => ({ ...current, version: changed ? current.version : profile.version,
      [field]: value === original ? undefined : value }));
  }
  const awaitingProfile = refreshing || submittedVersion === profile.version;
  const avatarDisabled = uploading || uncertainAvatar || awaitingProfile;
  const editLabel = t('account.editAvatar');
  useUnsavedChanges(changed || uncertainAvatar);

  function saved(version: string) {
    setSubmittedVersion(version);
    reloadProfile();
    notifications.show(t('account.profileSaved'), { severity: 'success', autoHideDuration: 3000 });
  }

  function refreshConflict() {
    reloadProfile();
    notifications.show(t('common:feedback.staleRecord'), { severity: 'warning', autoHideDuration: 4500 });
  }

  async function submitAvatar(file?: File) {
    if (inFlight.current || awaitingProfile) return;
    inFlight.current = true;
    setUploading(true);
    setAvatarError(undefined);
    const change = pending.current ?? { file, key: crypto.randomUUID(), version: profile.version };
    pending.current = change;
    try {
      if (uncertainAvatar && lookupReceipt) {
        try {
          await get<Result>('/management/operations/by-key/' + change.key);
        } catch (failure) {
          if (!(failure instanceof ApiError) || failure.status !== 404) throw failure;
          await avatarMutation<Result>(change.file, change.version, change.key);
        }
      } else {
        await avatarMutation<Result>(change.file, change.version, change.key);
      }
      pending.current = null;
      setUncertainAvatar(false);
      saved(change.version);
      reloadSession();
    } catch (failure) {
      setAvatarError(failure);
      const retry = !(failure instanceof ApiError) || failure.status >= 500;
      setUncertainAvatar(retry);
      if (!retry) pending.current = null;
      if (failure instanceof ApiError && [409, 412].includes(failure.status)) refreshConflict();
    } finally {
      inFlight.current = false;
      setUploading(false);
      if (input.current) input.current.value = '';
    }
  }

  return (
    <Box sx={{ maxWidth: '40rem' }}>
      <MutationForm endpoint="/management/me/profile" action={t('account.saveProfile')} lookupReceipt={lookupReceipt}
        disabled={!changed || conflict || !displayName || avatarDisabled}
        fields={() => ({
          display_name: displayName, phone: contactPhone, expected_version: profile.version,
          ...(employeeChanged && { employee_number: employee.trim() }),
          ...(zoneChanged && { time_zone: zone }),
        })}
        onSuccess={(result) => {
          setDraft({});
          saved(profile.version);
          if (zoneChanged) savedTimeZone(zone, result.version);
        }} onConflict={refreshConflict}>
        <Box>
          <Box sx={{ position: 'relative', width: 'fit-content' }}>
            <UserAvatar user={me} profile={profile} size="profile" />
            <ButtonBase type="button" aria-label={editLabel} aria-haspopup="menu" aria-expanded={Boolean(anchor)}
              aria-controls={anchor ? menuId : undefined} disabled={avatarDisabled} onClick={(event) => setAnchor(event.currentTarget)}
              sx={{ position: 'absolute', inset: 0, borderRadius: '50%', '&:hover': { bgcolor: 'action.hover' },
                '&.Mui-focusVisible': { outline: '2px solid', outlineColor: 'primary.main', outlineOffset: 3 } }}>
              <Box component="span" sx={{ position: 'absolute', insetInlineEnd: 0, bottom: 0, display: 'flex',
                alignItems: 'center', gap: 0.5, px: 1, py: 0.5, borderRadius: 1, border: 1, borderColor: 'divider',
                bgcolor: 'background.paper', color: 'text.primary', typography: 'body2' }}>
                <EditOutlined sx={{ fontSize: 16 }} />{t('account.edit')}
              </Box>
            </ButtonBase>
          </Box>
          <Menu anchorEl={anchor} open={Boolean(anchor)} onClose={() => setAnchor(null)}
            anchorOrigin={{ horizontal: 'right', vertical: 'bottom' }}
            transformOrigin={{ horizontal: 'right', vertical: 'top' }}
            slotProps={{ list: { id: menuId, 'aria-label': editLabel }, paper: { sx: { minWidth: 144 } } }}>
            <MenuItem disabled={avatarDisabled} onClick={() => { setAnchor(null); input.current?.click(); }}>
              {t(profile.has_avatar ? 'account.updateAvatar' : 'account.uploadAvatar')}
            </MenuItem>
            {profile.has_avatar && <MenuItem disabled={avatarDisabled} onClick={() => { setAnchor(null); void submitAvatar(); }}>
              {t('account.removeAvatar')}
            </MenuItem>}
          </Menu>
          <input type="file" ref={input} hidden accept="image/jpeg,image/png" disabled={avatarDisabled}
            onChange={(event) => { const file = event.currentTarget.files?.[0]; if (file) void submitAvatar(file); }} />
        </Box>
        {avatarError !== undefined && <Failure error={avatarError} />}
        {uncertainAvatar && <Alert severity="warning" action={<Button type="button" disabled={uploading || awaitingProfile} onClick={() => void submitAvatar()}>
          {t(lookupReceipt ? 'common:feedback.checkReceipt' : 'common:feedback.retrySubmit')}
        </Button>}>{t(lookupReceipt ? 'common:feedback.receiptPending' : 'common:feedback.retryPending')}</Alert>}
        {conflict && <Alert severity="warning">
          {t('account.profileConflict', { name: profile.display_name, phone: profile.phone || '—', zone: accountTimeZone(profile.time_zone) })}
          <Box>
            <Button onClick={() => setDraft({ ...draft, version: profile.version })}>{t('account.keepDraft')}</Button>
            <Button onClick={() => setDraft({})}>{t('account.discardDraft')}</Button>
          </Box>
        </Alert>}
        <Field label={t('common:fields.displayName')} name="name" required autoComplete="name" value={name}
          onChange={(event) => edit('name', event.target.value, profile.display_name)}
          slotProps={{ htmlInput: { maxLength: 160 } }} />
        <Field label={t('account.phoneOptional')} name="phone" type="tel" autoComplete="tel" value={phone}
          onChange={(event) => edit('phone', event.target.value, profile.phone ?? '')}
          slotProps={{ htmlInput: { maxLength: 32 } }} />
        {profile.employee_number !== undefined && <Field name="employee_number" label={t('account.employeeNumber')}
          helperText={t('account.employeeHint')} value={employee} autoComplete="off"
          slotProps={{ htmlInput: { pattern: ' *[A-Za-z0-9._\\-]{0,64} *' } }}
          onChange={event => edit('employee', event.target.value, profile.employee_number ?? '')} />}
        <TimeZoneField value={zone} onChange={(value) => edit('zone', value, accountTimeZone(profile.time_zone))} />
      </MutationForm>
    </Box>
  );
}
