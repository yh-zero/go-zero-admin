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

浏览器默认向 `/v1` 发送业务请求。开发服务器将 `/v1` 和 `/ping` 代理到 `http://127.0.0.1:7001`。要连接另一个后端，从前端目录将 [.env.example](.env.example) 复制为 `.env.local`，按需设置 `VITE_API_PROXY_TARGET`（代理目标）和 `VITE_API_BASE_URL`（浏览器请求前缀），重启 Vite。前端环境变量对浏览器可见。

## 参与开发

- 页面登记、权限和请求接入见[前端开发规范](AGENTS.md)，字段与业务行为见[共享 API 契约](../ai_document/api-contract.md)。全局主题在 [theme.ts](src/theme.ts)，布局在 [layouts](src/layouts)。
- [常规请求](src/utils/request.ts)和 [AI 流式对话](src/api/aiStream.ts)共用会话。自动刷新依赖 Web Locks，请使用本机地址或 HTTPS。
- 新安装使用[完整初始化 SQL](../go-zero-admin/data/db/init/mysql-all.sql)中的演示数据。维护旧联调样例时，先核对[导入脚本](scripts/seed-test-data.ps1)指定的本机容器和开发库，检查两份 SQL 的固定 ID 与冲突处理，备份目标库后再导入。

在前端目录按改动选择 [scripts](scripts) 中的回归。单项检查用 `pnpm typecheck` 和 `pnpm lint`，`pnpm build` 包含类型检查。提交前运行 `pnpm verify`，全部 Node 行为测试用 `pnpm test`。浏览器回归单独执行。

| 改动 | 定向回归 |
|---|---|
| 请求与共用会话 | `node --test scripts/request.test.mjs scripts/aiClient.test.mjs` |
| 部门写入与缓存 | `node --test scripts/deptInvalidation.test.mjs` 和 [部门交互](scripts/deptWrites.browser.js) |
| 菜单、角色与导出 | `node --test scripts/roleEditPatch.test.mjs` 和 [菜单与导出](scripts/menuAndExportAccess.browser.js)、[角色和文件](scripts/adminAccessAndRecovery.browser.js) |
| 登录动画 | 见[图集与浏览器验收](#更新登录页猫咪) |

上表的浏览器脚本在独立上下文中使用接口样本。启动 Vite 后执行 `playwright-cli open http://127.0.0.1:5999`，再运行 `playwright-cli run-code --filename=scripts/deptWrites.browser.js`，按需替换文件名。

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
