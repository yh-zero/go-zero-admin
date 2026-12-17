# go-zero-admin

⭐ **如果它能帮你少熬一次夜，求点一下右上角的 [Star](https://github.com/yh-zero/go-zero-admin)！**

[![CI](https://github.com/yh-zero/go-zero-admin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/yh-zero/go-zero-admin/actions/workflows/ci.yml) · [快速开始](#快速开始) · [界面预览](#界面预览) · [视频教程](https://www.bilibili.com/video/BV15mW76qE3J/) · [MIT 许可证](LICENSE)

**新项目第一天，就开始写业务。**

go-zero-admin 是基于 **go-zero + React + Ant Design** 的开源管理后台，内置登录、角色权限、操作审计和异步导出。

- **一条命令跑起基础后台**，MySQL 和 Redis 由 Docker Compose 一并启动。
- **按操作授权**，比如让主管查看本部门及下级部门的用户，只能导出本部门的名单。
- **照着[设备管理示例](ai_document/module-example.md)做新模块**，从建表、写接口到页面授权和 CSV 导出，都有可运行的代码。

## 快速开始

准备好 Git、Docker（支持 `linux/amd64` 容器）和 Docker Compose 2.24+。首次构建需要联网，已有数据卷请先看[升级说明](#已有数据库升级)。

```sh
git clone --recursive https://github.com/yh-zero/go-zero-admin.git
cd go-zero-admin
docker compose up -d --build --wait
```

打开 [http://127.0.0.1:18080](http://127.0.0.1:18080)，输入账号 `admin`、密码 `Admin@123456` 和页面验证码。演示账号仅供全新数据卷本地体验，部署前请修改密码。

| 想做什么 | 怎么开始 |
| --- | --- |
| 启用[文件管理与头像](ai_document/dev-guide.md#基础后台演示) | 在仓库根目录运行 `docker compose -f compose.yaml -f compose.files.yaml up -d --build --wait` |
| 免编译部署 | 若 [Releases](https://github.com/yh-zero/go-zero-admin/releases) 提供[部署包](ai_document/dev-guide.md#发布免编译部署包)，核对 `.sha256` 后解压。含 `images.tar` 的包需先执行 `docker load -i images.tar`。启动命令为 `docker compose up -d --wait` |
| 体验 App、多租户、AI 问答与审批工作流 | 启动[完整平台开发栈](ai_document/dev-guide.md#完整平台开发栈) |

### 已有数据库升级

空卷首次启动自动建库。已有库请先备份，再按[迁移指南](ai_document/dev-guide.md#数据库版本化迁移)升级。**不要重新导入初始化 SQL。** 缺少 `schema_migrations` 的旧库须先核对基线。

### 从资料到有来源的回答

在完整平台[配置聊天和 Embedding 模型](ai_document/dev-guide.md#ai-与邮件)，确认 Qdrant 已启动。在「AI 功能 → 知识库」新建知识库并导入[演示资料](ai_document/ai-rag/README.md)。状态变为「可使用」后即可提问，点击引用可查看原文。模型调用和向量化可能产生费用。

## 开发与贡献

在后端目录运行 `go run ./pkg/cmd/dev doctor` 检查工具。只改页面时，启动基础后台后在前端目录运行 `pnpm dev:demo`。

修改前请阅读[开发规范](AGENTS.md)，后端须遵守 [go-zero 官方规范](.ai-context/go-zero/00-instructions.md)。提交时请说明行为变化和验证结果。

- **项目** · [开发手册](ai_document/dev-guide.md) · [系统架构](ai_document/architecture.md) · [接口契约](ai_document/api-contract.md)
- **后端** · [开发规范](go-zero-admin/AGENTS.md) · [开发工具与代码生成](ai_document/dev-guide.md#开发工具) · [HTTP 定义](go-zero-admin/application/admin/api/desc/admin.api)
- **前端** · [本地开发与测试](go-zero-admin-react/README.md) · [开发规范](go-zero-admin-react/AGENTS.md)

## 界面预览

![管理工作台](ai_document/screenshots/dashboard.jpg)

<details>
<summary>展开查看猫咪登录动画、部门与角色授权、App 用户和租户管理</summary>

![猫咪登录动态](ai_document/screenshots/login-cat.gif)
![部门管理](ai_document/screenshots/departments.jpg)
![菜单管理](ai_document/screenshots/menus.jpg)
![角色授权](ai_document/screenshots/roles.jpg)
![APP 用户](ai_document/screenshots/app-users.jpg)
![APP 用户详情](ai_document/screenshots/app-user-details.jpg)
![租户管理](ai_document/screenshots/tenants.jpg)

</details>
