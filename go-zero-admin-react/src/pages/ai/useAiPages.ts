import { useQuery } from '@tanstack/react-query';
import { fetchMyMenus } from '../../api/auth';
import { getAccessiblePagePaths } from '../../router/menuRoutes';
import { useAuthStore } from '../../stores/auth';
import { queryKeys } from '../../utils/queryKeys';

export function useAiPages() {
  const menus = useQuery({ queryKey: [queryKeys.myMenus], queryFn: fetchMyMenus });
  const codes = useAuthStore(state => state.permCodes);
  const paths = menus.isSuccess && getAccessiblePagePaths(menus.data.list);
  return {
    canViewCalls: paths && paths.has('/ai/calls') && codes.includes('ai:call:list'),
    canTry: paths && paths.has('/ai/chat') && codes.includes('ai:chat:use'),
    canReadUsers: paths && paths.has('/sys/user'),
    canSetup: paths && paths.has('/ai/apps') && codes.includes('ai:app:list') && codes.includes('ai:app:save'),
  };
}
