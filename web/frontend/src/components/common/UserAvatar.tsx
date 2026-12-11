import Avatar from '@mui/material/Avatar';
import Box from '@mui/material/Box';
import type { GridColDef } from '@mui/x-data-grid';
import type { Profile } from '../../api/management';

// White initials retain contrast in both themes. A stable account key survives renames.
const colors = ['#3263a2', '#08766c', '#8050a1', '#9d4a63', '#996022', '#526f36', '#5153a1', '#216b86'];

function avatarColor(key: string) {
  let hash = 0;
  for (const char of key) hash = (Math.imul(hash, 31) + char.codePointAt(0)!) | 0;
  return colors[((hash ^ (hash >>> 16)) >>> 0) % colors.length];
}

interface Identity {
  id?: string;
  display_name: string;
  avatar_thumbnail?: string;
}

export default function UserAvatar({ user, profile, size = 'list' }: {
  user: Identity;
  profile?: Profile;
  size?: 'header' | 'overview' | 'profile' | 'list';
}) {
  const name = (profile?.display_name ?? user.display_name).trim();
  const src = profile?.has_avatar ? '/v1/profile/avatar?v=' + profile.version
    : user.avatar_thumbnail ? 'data:image/jpeg;base64,' + user.avatar_thumbnail : undefined;
  const side = { header: '100%', overview: { xs: 68, sm: 80 }, profile: { xs: 104, sm: 120 }, list: 28 }[size];
  return <Avatar component="span" alt="" aria-hidden="true" src={src} variant={size === 'header' ? 'square' : 'circular'}
    sx={{
      width: side, height: side, flexShrink: 0, fontWeight: 600,
      fontSize: { header: '0.875rem', overview: '1.875rem', profile: '3rem', list: '0.8125rem' }[size],
      '&.MuiAvatar-colorDefault': { bgcolor: avatarColor(user.id || name), color: '#fff' },
    }}>
    {Array.from(name)[0] || '?'}
  </Avatar>;
}

export function UserName({ user, label = user.display_name, noWrap = false }: { user: Identity; label?: string; noWrap?: boolean }) {
  return <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0, maxWidth: '100%', lineHeight: 1.5 }}>
    <UserAvatar user={user} />
    <Box component="span" title={noWrap ? label : undefined} sx={noWrap
      ? { minWidth: 0, whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis' }
      : { overflowWrap: 'anywhere', minWidth: 0 }}>{label}</Box>
  </Box>;
}

export function userColumn<R extends Identity>(headerName: string): GridColDef<R> {
  return {
    field: 'display_name', headerName, flex: 1, minWidth: 156, display: 'flex',
    renderCell: ({ row }) => <UserName user={row} noWrap />,
  };
}
