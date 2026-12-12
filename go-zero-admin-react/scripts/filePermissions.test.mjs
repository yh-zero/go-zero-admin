import assert from 'node:assert/strict';
import test from 'node:test';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { createServer } from 'vite';
import { Form } from 'antd';

test('文件列表按当前上传权限显示上传入口和可见性选择器，保留查询与头像解绑', async () => {
  const server = await createServer({ configFile: false, envFile: false, logLevel: 'error',
    optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, watch: null, ws: false } });
  const client = new QueryClient();
  try {
    const { default: FileList } = await server.ssrLoadModule('/src/pages/file/FileList.tsx');
    const { AvatarFormItem } = await server.ssrLoadModule('/src/components/AvatarFormItem.tsx');
    const { useAuthStore } = await server.ssrLoadModule('/src/stores/auth.ts');
    const render = (component, props) => renderToStaticMarkup(createElement(QueryClientProvider, { client }, createElement(component, props)));
    const upload = ['sys:file:upload'];
    function check(permissionsReady, permCodes, allowed) {
      // Zustand 服务端渲染读取初始快照，模拟权限刷新前后的快照变化。
      Object.assign(useAuthStore.getInitialState(), { permissionsReady, permCodes });
      const list = render(FileList);
      assert.match(list, /刷新文件列表/);
      assert.match(list, /文件名称/);
      assert.equal(list.includes('上传文件可见性'), allowed);
      assert.equal(list.includes('type="file"'), allowed);
      assert.equal(list.includes('>上传文件<'), allowed);
    }
    check(false, upload, false);
    check(true, upload, true);
    check(false, [], false);
    check(true, ['sys:file:delete'], false);
    const avatar = render(Form, { initialValues: { avatar_file_id: 7 },
      children: createElement(AvatarFormItem, { fileId: 7, onUploadingChange() {} }) });
    assert.match(avatar, /移除头像/);
    assert.doesNotMatch(avatar, /上传头像/);
  } finally {
    client.clear();
    await server.close();
  }
});
