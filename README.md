**简体中文** · [English](README.en.md)　｜　觉得有用？欢迎在 [GitHub 上点亮 ⭐ Star](https://github.com/yh-zero/go-zero-admin)

# go-zero-admin · Go + React 开源管理后台

[![CI](https://github.com/yh-zero/go-zero-admin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/yh-zero/go-zero-admin/actions/workflows/ci.yml) · [快速开始](#快速开始) · [30 秒演示](#界面预览) · [接入 AI](#接入-dify-和-ragflow) · [开发与贡献](#开发与贡献) · [视频教程](https://www.bilibili.com/video/BV15mW76qE3J/) · [MIT 许可证](LICENSE)

![go-zero-admin 项目封面，支持角色权限、多租户和 AI 工作台](ai_document/screenshots/cover.png)

**新项目第一天，就开始写业务。** go-zero-admin 基于 **go-zero、React、TypeScript 和 Ant Design**，内置登录、RBAC 角色权限、操作审计和异步 CSV 导出。

- **一条命令，5 个基础服务。** Docker Compose 启动前后端、MySQL 和 Redis，文件管理和 AI 按需开启。
- **查询、修改、导出分别授权。** 例如，主管可以查看下级部门的用户，却只能导出本部门的名单。接口由 Casbin 鉴权。
- **用原账号访问团队 AI。** 按角色开放 Dify 对话、工作流和 RAGFlow 知识库，回答附带的引用可直接查看。

## 快速开始

准备支持 `linux/amd64` 的 Docker 和 Compose 2.24+。已有数据卷请先看[升级说明](#已有数据库升级)。

**直接体验**可在[最新发布页](https://github.com/yh-zero/go-zero-admin/releases/latest)下载 `go-zero-admin-compose-*.tar.gz` 和对应 `.sha256`，校验后解压到新目录，运行 `docker compose up -d --wait`。若无法拉取 GHCR，选[含应用镜像的部署包](ai_document/dev-guide.md#发布免编译部署包)，先运行 `docker load -i images.tar`。两种方式都要能获取 MySQL 和 Redis 镜像。

**从源码构建**只需再安装 Git，首次构建需要联网。

```sh
git clone --recursive https://github.com/yh-zero/go-zero-admin.git
cd go-zero-admin
docker compose up -d --build --wait
```

打开 [http://127.0.0.1:18080](http://127.0.0.1:18080)，输入账号 `admin`、密码 `Admin@123456` 和页面验证码。新库演示账号仅供本地体验，部署前请修改密码。

| 我想用 | 如何开启 |
| --- | --- |
| 文件管理与头像 | [启用文件扩展](ai_document/dev-guide.md#基础后台演示)，使用 RustFS 存储文件 |
| AI 工作台 | [接入 Dify 和 RAGFlow](#接入-dify-和-ragflow)，只增加一个 `ai-rpc` 服务，复用现有 MySQL |
| App 用户、会员和多租户 | [启动完整平台](ai_document/dev-guide.md#完整平台开发栈) |

### 已有数据库升级

空卷首次启动会自动建表。已有 `v1.0.0` 库请先[备份并验证恢复](ai_document/dev-guide.md#数据库备份)，再按[迁移指南](ai_document/dev-guide.md#数据库版本化迁移)一次升级到 `v1.0.1`。**不要向已有库重新导入初始化 SQL。** 缺少 `schema_migrations` 或使用过未发布迁移的库，请先[核对基线](go-zero-admin/data/db/migrations/README.md#升级前检查)。

## 界面预览

**30 秒演示** · 限制主管的导出范围，配置租户管理员，给销售人员开放差旅助手，再从回答中查看报销制度原文。演示使用本地界面和模拟数据，含中英文字幕。

[![30 秒演示，依次操作角色、租户、AI 应用授权和知识库引用](ai_document/screenshots/demo.gif)](ai_document/screenshots/demo.gif)

以下画面来自本地完整平台，使用演示数据。点击图片可查看大图。

[![管理工作台展示用户、角色、文件、审计统计及最近操作](ai_document/screenshots/dashboard.jpg)](ai_document/screenshots/dashboard.jpg)

[![go-zero-admin 登录实录，输入密码时猫咪捂眼，登录成功后挥爪](ai_document/screenshots/login-cat.gif)](ai_document/screenshots/login-cat.gif)

### 角色与数据权限

| 哪些页面能进，哪些按钮能用 | 哪些用户能查、能改、能导出 |
| --- | --- |
| [![角色授权面板，分别勾选菜单入口与操作权限](ai_document/screenshots/roles.jpg)](ai_document/screenshots/roles.jpg) | [![部门主管的查询范围覆盖下级，写入和导出仅限本部门](ai_document/screenshots/role-range.jpg)](ai_document/screenshots/role-range.jpg) |

| 部门与成员 | 菜单与操作权限 |
| --- | --- |
| [![部门树、负责人及直属成员](ai_document/screenshots/departments.jpg)](ai_document/screenshots/departments.jpg) | [![管理菜单层级、页面路径和操作权限](ai_document/screenshots/menus.jpg)](ai_document/screenshots/menus.jpg) |

### 接入 Dify 和 RAGFlow

已有平台可直接接入，也可以先[独立部署其中一个](ai_document/dev-guide.md#独立部署-dify-或-ragflow)。按[连接指南](ai_document/dev-guide.md#ai-与邮件)配置根目录的 `.env`，再启动 AI 扩展。使用免编译部署包时去掉 `--build`。

```sh
docker compose -f compose.yaml -f compose.ai.yaml up -d --build --wait
```

全局超级管理员进入「AI 应用 → 应用管理」，首次点击「已有平台，开始接入」。向导能识别 Dify 表单参数，也能列出 RAGFlow 助手和数据集。启用应用后，为成员分配应用角色和工作台使用权限。模型调用可能产生费用。

要接入多个实例，可在「平台连接 → 新增连接」分别填写 API 地址和密钥，保存前点击「测试连接」。公网 HTTPS 地址可直接填写，内网或 HTTP 地址需先加入允许列表。每个 Dify 应用使用独立的应用密钥。

| 接入向导 | 应用与角色授权 |
| --- | --- |
| [![Dify 接入向导识别应用后，管理员选择授权角色](ai_document/screenshots/ai-wizard.jpg)](ai_document/screenshots/ai-wizard.jpg) | [![管理 Dify 智能助手、RAGFlow 知识检索和知识问答](ai_document/screenshots/ai-apps.jpg)](ai_document/screenshots/ai-apps.jpg) |

| 知识检索与引用 | 调用记录 |
| --- | --- |
| [![AI 工作台检索 RAGFlow 知识库并展示原文来源](ai_document/screenshots/ai-chat.jpg)](ai_document/screenshots/ai-chat.jpg) | [![按应用查看调用状态、耗时和已知 Token 用量](ai_document/screenshots/ai-calls.jpg)](ai_document/screenshots/ai-calls.jpg) |

### App 用户与多租户

[![App 用户列表，支持账号审核、停用和登录设备管理](ai_document/screenshots/app-users.jpg)](ai_document/screenshots/app-users.jpg)

| App 用户详情 | 创建独立租户 |
| --- | --- |
| [![App 用户资料、会员和登录设备入口](ai_document/screenshots/app-user-details.jpg)](ai_document/screenshots/app-user-details.jpg) | [![租户创建表单，设置租户标识和初始管理员](ai_document/screenshots/tenants.jpg)](ai_document/screenshots/tenants.jpg) |

## 开发与贡献

想加第一个业务模块？从[可运行的设备管理示例](ai_document/module-example.md)开始，走通建表、生成接口、页面授权和 CSV 导出。

按[后端规范](go-zero-admin/AGENTS.md)准备生成工具，按[前端指南](go-zero-admin-react/README.md#本地开发)安装依赖。从根目录使用[统一开发入口](ai_document/dev-guide.md#开发工具)，在 Bash 中把 `./dev.ps1` 换成 `sh dev.sh`。

| 目标 | 命令 |
| --- | --- |
| 检查环境、查看运行版本和数据库状态 | `./dev.ps1 doctor`、`./dev.ps1 status` |
| 生成可运行的设备管理副本 | `./dev.ps1 example device ../gozero-device` |
| 核对接口、前端类型和权限 | `./dev.ps1 check all` |
| 运行前后端自检与跨端检查 | `./dev.ps1 verify all` |

在 10 万用户、100 万条审计记录下，对照[2 核 4 GiB 实测](ai_document/performance-2c4g.md)与[4 核 8 GiB 实测](ai_document/performance-4c8g.md)，查看日常查询、极限压力和恢复表现。另见[性能测量与复测命令](ai_document/performance.md)。

贡献前请阅读 [AGENTS.md](AGENTS.md)。使用 AI 编程助手时，可直接复用[任务示例和验收清单](ai_document/module-example.md#ai-辅助开发)。提交时请说明改动和验证结果。
