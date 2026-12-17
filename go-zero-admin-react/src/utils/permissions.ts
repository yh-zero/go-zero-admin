export function requiredWritePermission(method: string, url: string): string | undefined {
  const verb = method.toUpperCase();
  if (verb === 'POST' && url === '/sys/export/tasks') return 'sys:export:manage';
  if (verb === 'POST' && (url === '/sys/notification' || /^\/sys\/notification\/\d+\/offline$/.test(url))) return 'sys:notification:manage';
  if (verb === 'POST' && url === '/sys/ai/messages/stream') return 'ai:chat:use';
  if (verb === 'POST' && url === '/sys/ai/apps') return 'ai:app:save';
  if (verb === 'PUT' && /^\/sys\/ai\/apps\/\d+$/.test(url)) return 'ai:app:save';
  if (verb === 'DELETE' && /^\/sys\/ai\/apps\/\d+(?:\?.*)?$/.test(url)) return 'ai:app:delete';
  if (verb === 'PUT' && /^\/sys\/ai\/apps\/\d+\/roles$/.test(url)) return 'ai:app:grant';
  if (verb === 'POST' && /^\/sys\/ai\/apps\/\d+\/test$/.test(url)) return 'ai:app:test';
  if (verb === 'PUT' && /^\/sys\/app\/users\/\d+$/.test(url)) return 'sys:app:user:edit';
  if (verb === 'PUT' && /^\/sys\/app\/feedback\/\d+$/.test(url)) return 'sys:app:feedback:reply';
  if (verb === 'POST' && /^\/sys\/app\/users\/\d+\/review$/.test(url)) return 'sys:app:user:review';
  if (verb === 'PUT' && /^\/sys\/app\/users\/\d+\/avatar$/.test(url)) return 'sys:app:user:avatar';
  if (verb === 'DELETE' && /^\/sys\/app\/users\/\d+\/sessions\/[^/]+$/.test(url)) return 'sys:app:session:revoke';
  if (verb === 'POST' && url === '/sys/app/memberships') return 'sys:app:membership:grant';
  if (verb === 'DELETE' && /^\/sys\/app\/memberships\/\d+$/.test(url)) return 'sys:app:membership:revoke';
  if (verb === 'POST' && url === '/sys/user/import') return 'sys:user:import';
  const match = /^\/sys\/(user|role|dept|menu|dict|api|file)\/(create|\d+)(?:\/(password|menus))?$/.exec(url);
  if (!match) return undefined;
  const [, module, target, operation] = match;
  if (verb === 'POST' && target === 'create') return 'sys:' + module + ':add';
  if (verb === 'POST' && module === 'user' && operation === 'password') return 'sys:user:reset-password';
  if (verb === 'POST' && module === 'role' && operation === 'menus') return 'sys:role:menus';
  if (verb === 'PUT') return 'sys:' + module + ':edit';
  if (verb === 'DELETE') return 'sys:' + module + ':delete';
  return undefined;
}
