import { useEffect, useRef, useState } from 'react';
import AppsRounded from '@mui/icons-material/AppsRounded';
import Avatar from '@mui/material/Avatar';
import type { PersonalApplication } from '../../api/management';

export default function ApplicationLogo({ app }: { app: PersonalApplication }) {
  const ref = useRef<HTMLDivElement>(null);
  const [loaded, setLoaded] = useState<string>();
  const src = app.has_logo ? '/v1/management/me/applications/' + app.id + '/logo' +
    (app.branding_version ? '?v=' + encodeURIComponent(app.branding_version) : '') : undefined;
  useEffect(() => {
    const node = ref.current;
    if (!node || !src) {
      setLoaded(undefined);
      return;
    }
    // MUI preloads any assigned src, even with loading="lazy" on the img.
    const observer = new IntersectionObserver(([entry]) => {
      if (entry.isIntersecting) {
        setLoaded(src);
        observer.disconnect();
      }
    }, { root: node.closest('main'), rootMargin: '240px 0px' });
    observer.observe(node);
    return () => observer.disconnect();
  }, [src]);
  return <Avatar ref={ref} variant="rounded" alt="" src={loaded === src ? src : undefined}
    sx={{ bgcolor: 'action.hover', color: 'text.secondary', width: 40, height: 40, '& .MuiAvatar-img': { objectFit: 'contain' } }}>
    <AppsRounded />
  </Avatar>;
}
