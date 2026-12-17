import { matchPath } from 'react-router-dom';

export const hiddenPageLinks = [
  { name: 'ai_workflow_editor', path: '/ai/workflows/new', title: '新建常用流程', menuPath: '/ai/workflows' },
  { name: 'ai_workflow_editor', path: '/ai/workflows/:id/edit', title: '编辑常用流程', menuPath: '/ai/workflows' },
  { name: 'ai_knowledge_workspace', path: '/ai/knowledge/:id', title: '知识库工作区', menuPath: '/ai/knowledge' },
] as const;

export function hiddenPageForPath(path: string) {
  return hiddenPageLinks.find(page => {
    const match = matchPath({ path: page.path, end: true, caseSensitive: true }, path);
    return match && Object.values(match.params).every(value => value && /^[1-9]\d*$/.test(value));
  });
}
