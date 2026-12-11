import { createContext, useContext, useEffect, useEffectEvent, type ReactNode } from 'react';
import { messageEndpoint, messageReadEvent } from '../api/messages';
import { useResource } from './useResource';

type UnreadMessages = ReturnType<typeof useResource<{ unread: number }>>;
const UnreadMessagesContext = createContext<UnreadMessages | null>(null);

export function UnreadMessagesProvider({ restricted, enabled = true, children }: { restricted: boolean; enabled?: boolean; children: ReactNode }) {
  const count = useResource<{ unread: number }>(enabled ? messageEndpoint(restricted) + '/unread' : null);
  const refresh = useEffectEvent(() => { if (!document.hidden) count.reload(); });

  useEffect(() => {
    if (!enabled) return;
    const refreshVisible = () => refresh();
    const interval = window.setInterval(refreshVisible, 60_000);
    document.addEventListener('visibilitychange', refreshVisible);
    window.addEventListener('focus', refreshVisible);
    window.addEventListener(messageReadEvent, refreshVisible);
    return () => {
      window.clearInterval(interval);
      document.removeEventListener('visibilitychange', refreshVisible);
      window.removeEventListener('focus', refreshVisible);
      window.removeEventListener(messageReadEvent, refreshVisible);
    };
  }, [enabled]);

  return <UnreadMessagesContext.Provider value={count}>{children}</UnreadMessagesContext.Provider>;
}

export function useUnreadMessages() {
  const count = useContext(UnreadMessagesContext);
  if (!count) throw new Error('UnreadMessagesProvider is required.');
  return count;
}
