# go-zero-admin

[![CI](https://github.com/yh-zero/go-zero-admin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/yh-zero/go-zero-admin/actions/workflows/ci.yml) · [视频教程](https://www.bilibili.com/video/BV15mW76qE3J/) · [MIT 许可证](LICENSE)

go-zero-admin 是基于 go-zero、React 和 Ant Design 的开源管理后台。开箱即可管理用户、部门、角色权限、文件和审计记录，并提供登录失败锁定、登录设备管理、安全事件和异常登录提醒。配置模型后，还可以用自己的资料进行知识库问答，运行带审批的工作流并查看用量。

## 快速开始

准备 Docker（支持 `linux/amd64` 容器）和 Docker Compose 2.24+。基础版启动 Web、API、admin-rpc、MySQL、Redis，首次启动需要拉取缺少的公共镜像。

**免编译部署**。从 [Releases](https://github.com/yh-zero/go-zero-admin/releases) 选择带部署包的版本，核对同名 `.sha256` 后解压到新目录。完整包需先加载内含的应用镜像。若选择较小的 `go-zero-admin-compose-*.tar.gz`，跳过第一行，由 Docker 按固定摘要拉取同版应用镜像。已有数据卷请先阅读[升级说明](#已有数据库升级)。

```sh
docker load -i images.tar
docker compose up -d --wait
```

**从源码运行**。未发布部署包的版本可用以下命令，首次编译需要联网下载依赖。

```sh
git clone --recursive https://github.com/yh-zero/go-zero-admin.git
cd go-zero-admin
docker compose up -d --build --wait
```

命令成功后打开[本地管理后台](http://127.0.0.1:18080)。全新数据卷的演示账号是 `admin`，密码是 `Admin@123456`。输入页面上的图形验证码，登录后从工作台进入 **系统管理 → 用户管理**，在「用户列表」中确认能看到初始化的管理员。

需要文件管理和头像时，在同一目录运行 `docker compose -f compose.yaml -f compose.files.yaml up -d --wait`。从源码更新时加 `--build`。停止时使用相同的文件组合执行 `down`，保留数据卷。模式切换、端口与排障见[基础后台演示](ai_document/dev-guide.md#基础后台演示)。

开发 AI、App 或租户功能时，使用后端子目录里的[完整平台开发栈](ai_document/dev-guide.md#完整平台开发栈)。

### 已有数据库升级

空卷首次启动会自动建库。已有数据库请先备份，按[数据库版本化迁移](ai_document/dev-guide.md#数据库版本化迁移)选择演示、平台或租户环境。迁移默认只读查看状态，显式执行 `up` 会先预检、再升级并复核版本。**不要重新导入初始化 SQL。没有 `schema_migrations` 的旧库必须先核对基线。** [审计、导出和通知自动清理](ai_document/dev-guide.md#审计导出和通知保留期)默认关闭。

## 从资料到有来源的回答

先启动完整平台开发栈及其前端。在后端 `.env.local` 配置聊天模型密钥（默认 DeepSeek 使用 `AI_DEEPSEEK_KEY`）；知识库还需要独立的 Embedding 密钥 `AI_QWEN_KEY` 和 Compose 中的 Qdrant。修改后在后端目录运行 `docker compose --env-file .env.local up -d --force-recreate ai-rpc`。模型调用和向量化可能产生供应商费用。[模型与邮件配置](ai_document/dev-guide.md#ai-与邮件)

进入「AI 功能 → 知识库」，新建知识库，导入一篇 UTF-8 TXT 或 Markdown（每篇最多 64 KiB）。等资料显示「可使用」，输入问题查找原文，再生成带引用的回答。点击来源可打开对应原文。可以从仓库提供的[演示资料和测试问题](ai_document/ai-rag/README.md)开始。

## 开发与贡献

修改前先读[根开发规范](AGENTS.md)。后端开发必须遵守 [go-zero 官方规范](.ai-context/go-zero/00-instructions.md)。提交时说明受影响的行为和验证结果。

| 任务 | 入口 |
|---|---|
| 启动、配置、备份与排障 | [开发手册](ai_document/dev-guide.md) · [数据库迁移](ai_document/dev-guide.md#数据库版本化迁移) |
| 了解服务分工、租户隔离与部门授权 | [系统架构](ai_document/architecture.md) |
| 核对接口行为、字段与错误码 | [共享契约](ai_document/api-contract.md) · [HTTP 定义](go-zero-admin/application/admin/api/desc/admin.api) |
| 修改 API、RPC 或数据模型 | [后端规范](go-zero-admin/AGENTS.md) · [生成脚本](go-zero-admin/data/scripts/gen.ps1) |
| 开发页面、配置代理与运行前端测试 | [前端说明](go-zero-admin-react/README.md) · [前端规范](go-zero-admin-react/AGENTS.md) |
| 验证知识库问答 | [演示资料与人工问题](ai_document/ai-rag/README.md) · [冻结语料清单](ai_document/ai-rag/business-corpus-provenance.json) |

## 界面预览

![猫咪登录动态](ai_document/screenshots/login-cat.gif)
![管理工作台](ai_document/screenshots/dashboard.jpg)
![部门管理](ai_document/screenshots/departments.jpg)
![菜单管理](ai_document/screenshots/menus.jpg)
![角色授权](ai_document/screenshots/roles.jpg)
![APP 用户](ai_document/screenshots/app-users.jpg)
![APP 用户详情](ai_document/screenshots/app-user-details.jpg)
![租户管理](ai_document/screenshots/tenants.jpg)
