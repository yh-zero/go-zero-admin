import { defineConfig, loadEnv, searchForWorkspaceRoot } from 'vite';
import react from '@vitejs/plugin-react';
export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'VITE_');
  const target = env.VITE_API_PROXY_TARGET || (mode === 'demo' ? 'http://127.0.0.1:18080' : 'http://127.0.0.1:7001');
  return {
    plugins: [react()],
    build: {
      rolldownOptions: {
        output: {
          // React 运行时和请求依赖独立缓存，antd 组件仍随页面按需加载。
          codeSplitting: {
            groups: [
              { name: 'react-vendor', test: /node_modules[\\/](?:react|react-dom|scheduler)[\\/]/ },
              { name: 'data-vendor', test: /node_modules[\\/](?:axios|@tanstack[\\/](?:react-query|query-core))[\\/]/ },
            ],
          },
        },
      },
    },
    server: {
      host: '127.0.0.1', port: 5999, strictPort: true,
      fs: {
        // 仅开放前端工作区根目录，保留其他后端文件的访问边界。
        allow: [searchForWorkspaceRoot(process.cwd())],
      },
      proxy: {
        '/v1': { target, changeOrigin: true },
        '/ping': { target, changeOrigin: true },
      },
    },
  };
});
