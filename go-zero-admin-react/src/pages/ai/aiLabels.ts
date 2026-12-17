import type { AiKind, AiPlatform, AiStatus } from '../../api/types';

export const platforms: Record<AiPlatform, string> = { dify: 'Dify', ragflow: 'RAGFlow' };
export const kinds: Record<AiKind, string> = { chat: '对话', workflow: '工作流', retrieval: '检索' };
export const statuses: Record<AiStatus, string> = {
  succeeded: '成功', failed: '失败', timeout: '超时', running: '进行中', cancelled: '已取消', unknown: '结果未知',
};
