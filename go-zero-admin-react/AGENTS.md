# 前端开发规范

先读[根规范](../AGENTS.md)。本页补充 React 前端的目录、状态、对接与验证约定。

## 1. 技术栈与依赖

沿用现有 React、TypeScript 严格模式、Vite、antd、TanStack Query 和 zustand。Node、pnpm 与依赖版本见 [package.json](package.json) 和[锁文件](pnpm-lock.yaml)。新增依赖须事先说明理由并取得授权。

## 2. React 规范

使用函数组件和 Hooks。组件文件用 PascalCase，Hook 用 `useXxx`，工具函数用 camelCase。显式声明 props 类型，事件回调用 `onXxx`，列表 key 使用稳定标识。保持渲染纯净；订阅与资源释放成对处理，用户操作由事件或 Mutation 发起。组件或 Hook 按独立职责、复用或测试需要拆分。

## 3. 接口对接

- 常规业务请求经 [request.ts](src/utils/request.ts)，流式传输在 [src/api](src/api) 封装，复用认证、刷新、部门上下文和会话取消逻辑。组件通过 API 函数发起请求。
- 请求和响应类型从 [types.ts](src/api/types.ts) 导入，按[共享契约](../ai_document/api-contract.md)及后端 `.api` 手工核对。组件自行定义 Props 和局部 UI 类型。
- 请求层处理共用错误和会话失效。页面保留可恢复的输入，避免重复提示。详情未完整加载或失败时禁用提交，保存和删除在执行期间防止双击或回车重复提交。
- 部分更新按字段核对省略、`null`、空字符串、空数组、`0` 和 `false`。未编辑字段按契约省略，不能用表单默认值覆盖。写入超时或断连时先核实结果，禁止盲目重放。

## 4. 状态归属

- 服务端数据用 Query 和 Mutation，根键集中在 [queryKeys.ts](src/utils/queryKeys.ts)。表单值由 antd Form 管理，展开与选择由组件管理，会话、权限快照和主题由 zustand 管理。
- 跨页面失效复用 [queryInvalidation.ts](src/utils/queryInvalidation.ts)。写入成功后先取消可能回填旧值的查询，只刷新受影响数据。仅在结果完整且分页、排序和对象存续确定时直接回填，乐观更新必须能回滚。
- 退出、切换账号或部门后，迟到响应不得回写或清除新身份的会话、权限和缓存。流式增量及未确认的异步结果仅临时展示，中断后按原操作标识核查。

## 5. 页面与权限登记

- 在 `src/pages/<模块>/` 实现页面，在 [registry.ts](src/router/registry.ts) 的 `pages` 注册。独立菜单页还要登记 `pageLinks`，核对后端菜单的 `name`、`path` 和 `component`。
- 沿用父菜单的详情、编辑等隐藏子页，在 [hiddenPages.ts](src/router/hiddenPages.ts) 登记 `hiddenPageLinks` 和 `menuPath`。含动态参数时核对 `hiddenPageForPath` 匹配实际 URL。
- 纯前端任务只核对菜单、按钮权限和接口。需要改表、菜单种子或服务端授权时指出缺口，按已确认的跨端范围由后端维护初始化 SQL 和[旧库迁移](../ai_document/dev-guide.md#数据库版本化迁移)。双方核对字段与授权结果。

## 6. 安全

令牌经现有 zustand 会话存储和统一传输逻辑管理，退出时清理。权限码组件控制界面显示，服务端仍须鉴权。后端内容用文本转义渲染，禁止用 `dangerouslySetInnerHTML` 展示。客户端配置采用 `VITE_` 前缀，不存密钥。

## 7. 样式与易读

沿用 antd 主题和 `@ant-design/icons`，公共布局样式放入 `index.css` 或 CSS 模块。避免大块内联样式和用 emoji 充当图标，提交前移除调试输出。图片和动画预留布局空间，加载失败有稳定的备用展示，卸载时释放定时器、监听和动画资源。

## 8. 开发验证与提交前自检

按[验证阶段](../AGENTS.md#9-任务完成定义)选择[定向回归](README.md#参与开发)。开发中 lint 限定改动文件，资源打包或配置改动验证实际构建。提交前运行 `pnpm verify`（lint、类型检查、构建），CI 另跑 `pnpm test`。

- 查询与会话覆盖旧请求迟到、切换身份、刷新失败和重试。流式响应验证终帧、断流、取消和身份切换。
- 页面交互在浏览器实测成功和失败，按影响覆盖折叠展开、拖拽边界、双击、资源首次加载、快速切换和加载失败。
