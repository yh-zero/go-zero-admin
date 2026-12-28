# go-zero-admin-react

React 管理后台使用 TypeScript、Vite、antd 和 TanStack Query，连接本项目的 admin-api。首次运行整套服务，请从[项目快速开始](../README.md#快速开始)进入。

## 本地开发

从仓库根目录打开终端。Node 和 pnpm 版本见 [package.json](package.json) 的 `engines` 和 `packageManager`。

```powershell
cd go-zero-admin-react
pnpm install --frozen-lockfile
pnpm dev
```

打开 [http://127.0.0.1:5999](http://127.0.0.1:5999)。端口已被占用时 Vite 会报错；如果已有本项目的开发服务器，可直接复用。

浏览器默认向 `/v1` 发送业务请求。按已启动的后端选择开发命令，两种模式都代理 `/v1` 和 `/ping`。

| 后端 | 前端命令 | 默认代理目标 |
|---|---|---|
| [基础版演示栈](../compose.yaml) | `pnpm dev:demo` | `http://127.0.0.1:18080` |
| [完整平台](../go-zero-admin/docker-compose.yml)或宿主 API | `pnpm dev` | `http://127.0.0.1:7001` |

环境变量或 `.env.local` 中的 `VITE_API_PROXY_TARGET` 优先于上表默认值。要连接其他后端，可从前端目录将 [.env.example](.env.example) 复制为 `.env.local`，按需调整代理目标并重启 Vite。`VITE_API_BASE_URL` 控制浏览器请求前缀，使用 Vite 代理时保留 `/v1`。前端环境变量对浏览器可见。

## 参与开发

- 页面登记、权限和请求接入见[前端开发规范](AGENTS.md)，字段与业务行为见[共享 API 契约](../ai_document/api-contract.md)。全局主题在 [theme.ts](src/theme.ts)，布局在 [layouts](src/layouts)。
- [常规请求](src/utils/request.ts)和 [AI 流式对话](src/api/aiStream.ts)共用会话。自动刷新依赖 Web Locks，请使用本机地址或 HTTPS。
- 新安装使用[完整初始化 SQL](../go-zero-admin/data/db/init/mysql-all.sql)中的演示数据。维护旧联调样例时，先核对[导入脚本](scripts/seed-test-data.ps1)指定的本机容器和开发库，检查两份 SQL 的固定 ID 与冲突处理，备份目标库后再导入。

安装前端依赖后，从仓库根目录按改动运行跨端检查。其他终端可将 `./dev.ps1` 换成 `sh dev.sh`。

- `./dev.ps1 check contract` 先核对 API 生成物，再用临时客户端说明[比对请求和显式结果类型](scripts/check-contract.mjs)，覆盖路径、参数位置、必填项和嵌套字段。SSE 和 CSV 核对请求与传输协议，事件和文件内容另做行为回归。动态调用等标为「待核对」的项目需按共享契约人工确认。
- `./dev.ps1 check permissions` 联查后端保护路由、页面登记、隐藏页继承和[按钮、请求预检与初始化授权](scripts/check-permissions.mjs)。公开、本人和部分平台专属接口单独处理。实际角色权限、部门隔离和旧库升级仍需单独验证。

在前端目录按改动选择 [scripts](scripts) 中的回归。单项检查用 `pnpm typecheck` 和 `pnpm lint`，`pnpm build` 包含类型检查。提交前运行 `pnpm verify`，全部 Node 行为测试用 `pnpm test`。浏览器回归单独执行。

| 改动 | 定向回归 |
|---|---|
| 契约与权限检查脚本 | `node --test scripts/clientChecks.test.mjs` |
| 请求与共用会话 | `node --test scripts/request.test.mjs scripts/aiClient.test.mjs` |
| AI 应用 | `node --test scripts/aiClient.test.mjs scripts/chatScroll.test.mjs scripts/safeMarkdown.test.mjs`、[工作台、应用授权与调用记录](scripts/aiApps.browser.js)、[历史分页、请求次数与草稿](scripts/aiHistory.browser.js)、[连接、接入向导与动态表单](scripts/aiSetup.browser.js)和[参数重识别与连接测试](scripts/aiManagement.browser.js) |
| 部门写入与缓存 | `node --test scripts/deptInvalidation.test.mjs` 和 [部门交互](scripts/deptWrites.browser.js) |
| 开发代理与路由登记 | `node --test scripts/devProxy.test.mjs scripts/pageRegistry.test.mjs` |
| 菜单、字典、通知与导出 | `node --test scripts/resourceEditPatch.test.mjs scripts/resourceInvalidation.test.mjs` 和 [编辑冲突与导出权限](scripts/resourceEditing.browser.js)、[菜单与导出](scripts/menuAndExportAccess.browser.js) |
| 角色与文件 | `node --test scripts/roleEditPatch.test.mjs` 和 [角色和文件](scripts/adminAccessAndRecovery.browser.js) |
| 登录动画 | [按屏宽加载与故障回退](scripts/loginResources.browser.js) 和[图集与浏览器验收](#更新登录页猫咪) |

上表的浏览器脚本在独立上下文中使用接口样本。启动 Vite 后，另开终端进入前端目录，用本机 Chrome 运行所选脚本。首次执行时 npx 会下载指定版本的 CLI，无需全局安装。

```powershell
$cli = @('--yes', '--package=@playwright/cli@0.1.26', 'playwright-cli', '-s=admin-regression')
npx @cli open http://127.0.0.1:5999 --browser=chrome
npx @cli run-code --filename=scripts/resourceEditing.browser.js
npx @cli close
```

### 新增业务页面

1. 参考[字典列表](src/pages/dict/DictPage.tsx)与[编辑表单](src/pages/dict/DictForm.tsx)，在 `src/pages/<模块>/` 实现页面。按共享契约和后端 `.api` 在 [types.ts](src/api/types.ts) 维护接口类型，参考 [dict.ts](src/api/dict.ts) 封装请求。
2. 在 [registry.ts](src/router/registry.ts) 登记懒加载组件和独立页面。页面的 `name`、`path` 与组件标识需和初始化菜单一致。沿用父菜单的子页只需登记组件与 [hiddenPageLinks](src/router/hiddenPages.ts)，将 `menuPath` 指向父页面，动态参数按正整数匹配。
3. 为按钮配置权限码和所需接口关联，界面用 [Auth](src/components/Auth.tsx) 控制显示，受限写入在 [permissions.ts](src/utils/permissions.ts) 登记预检。新增权限需同步后端注册、授权、初始化菜单和[旧库迁移](../ai_document/dev-guide.md#数据库版本化迁移)。
4. 将缓存根键放入 [queryKeys.ts](src/utils/queryKeys.ts)，在 [queryInvalidation.ts](src/utils/queryInvalidation.ts) 按身份取消旧查询并刷新受影响数据。支持原值校验的编辑可参考[菜单与字典差异提交](src/utils/resourceEditPatch.ts)，仅发送改动字段及对应原值。
5. 运行上表的路由登记和模块回归，分别验证可读、可写、无权、冲突重载与切换部门。

### 更新登录页猫咪

只维护 [login-cat-atlas.png](src/assets/login-cat-atlas.png)。动作由 ImageGen 为本项目生成，造型参考[登录猫咪视频](https://www.douyin.com/video/7698291534474562856)。图集使用透明、非交错的 RGBA8 静态 PNG，宽高均须能被 3 整除。当前图集为 1536 × 1536 像素，各帧缩放一致，脚掌基线为 y = 460，足部中心为 x = 256（单帧像素坐标）。

按下表排列九帧，从左到右逐行读取。

| 第 1 列 | 第 2 列 | 第 3 列 |
|---|---|---|
| 正面闲置 | 向画面左看 | 向画面右看 |
| 半抬前爪 | 完全捂眼 | 放爪至胸前 |
| 成功挥爪 | 失败低头 | 正面闭眼 |

抬起的前爪在地面上不能有残影，闭眼帧只改正面图的眼部。替换图集后，在前端目录运行[生成器](scripts/build-login-cat.mjs)、切图和[动画测试](scripts/loginCat.test.mjs)。生成器将九帧写入 [login-cat.riv](public/mascots/login-cat.riv)，并用首帧更新备用图 [login-cat.png](public/mascots/login-cat.png)。

```powershell
node scripts/build-login-cat.mjs public/mascots/login-cat.riv src/assets/login-cat-atlas.png
node --test scripts/pngSpriteAtlas.test.mjs scripts/loginCat.test.mjs
```

在浏览器打开登录页，检查[动画](src/pages/login/RiveLoginCat.tsx)能否随鼠标左右转头、在密码框快速聚焦和失焦时捂眼和放爪。验证[登录反馈](src/pages/login/useLoginFeedback.ts)时，失败应低头，成功应挥爪并在约 1.1 秒后跳转。动画加载失败时应显示备用图，宽度小于 768 像素时应隐藏猫咪。窄屏或动画未就绪时，登录成功应直接跳转。
