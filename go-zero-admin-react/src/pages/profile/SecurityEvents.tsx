import { fetchSecurityEvents } from '../../api/auth';
import { SecurityEventList } from '../../components/SecurityEventList';
import { queryKeys } from '../../utils/queryKeys';

export function SecurityEvents() {
  return <SecurityEventList queryKey={[queryKeys.securityEvents]} queryFn={fetchSecurityEvents} />;
}
