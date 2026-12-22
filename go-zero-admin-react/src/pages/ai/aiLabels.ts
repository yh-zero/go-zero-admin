import type { AiKind, AiPlatform, AiProtocol, AiStatus } from '../../api/types';

export const platforms: Record<AiPlatform, string> = { dify: 'Dify', ragflow: 'RAGFlow' };
export const protocols: Record<AiProtocol, string> = { dify: 'Dify', auto: '自动探测', v1: 'v1', legacy: 'legacy' };
export const kinds: Record<AiKind, string> = { chat: '对话', workflow: '工作流', retrieval: '检索' };
export const statuses: Record<AiStatus, string> = {
  succeeded: '成功', failed: '失败', timeout: '超时', running: '进行中', cancelled: '已取消', unknown: '结果未知',
};

export const requestIdPattern = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;

const errorHints: Record<string, string> = {
  auth: '请核对平台密钥和资源访问权限。',
  rate_limit: '平台限流，请稍后核对配额和并发限制。',
  not_found: '请核对 API 地址和目标应用或数据集是否仍存在。',
  schema: '请在接入诊断中核对上游参数，按需重新识别并保存。',
  upstream: '请检查上游服务状态和应用运行记录。',
  connection: '请检查连接启停状态、允许的地址和服务端配置。',
  deadline: '等待超时，请先核对上游执行结果，避免重复调用。',
  incomplete: '未收到完整结果，请先核对上游执行记录。',
  cancelled: '请求已取消，上游仍可能产生用量。',
  protocol: '请核对平台版本与连接协议。',
};
export function errorHint(code: string) {
  return Object.hasOwn(errorHints, code) ? errorHints[code] : '请根据请求标识联系管理员核查。';
}
