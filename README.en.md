[简体中文](README.md) · **English**　｜　Found this useful? [⭐ Star it on GitHub](https://github.com/yh-zero/go-zero-admin)

# go-zero-admin · Open-source admin panel for Go and React

[![CI](https://github.com/yh-zero/go-zero-admin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/yh-zero/go-zero-admin/actions/workflows/ci.yml) · [Quick start](#quick-start) · [30-second tour](#screenshots) · [Dify and RAGFlow](#connect-dify-and-ragflow) · [Contributing](#development-and-contributing) · [Video tutorial in Chinese](https://www.bilibili.com/video/BV15mW76qE3J/) · [MIT license](LICENSE)

![go-zero-admin full-stack starter for Go and React with RBAC, multi-tenancy, and an AI workspace](ai_document/screenshots/cover.png)

Start with authentication, role-based access control (RBAC), audit logs, and background CSV exports built on **go-zero, React, TypeScript, and Ant Design**.

- **Start with five services.** Docker Compose runs the web UI, API, `admin-rpc`, MySQL, and Redis. Add file storage or AI when you need them.
- **Control who can view, edit, and export user records.** A manager can view users in subdepartments while exporting only their own department’s roster. Casbin enforces API permissions.
- **Manage access to AI tools by role.** Members use their existing accounts to chat, run Dify workflows, and search RAGFlow knowledge bases. Open a citation to read the source excerpt when available.

## Quick start

Use Docker with `linux/amd64` support and Docker Compose 2.24 or later. If you have an existing volume, [check the upgrade instructions](#upgrading-an-existing-database) first.

### Build from source

The first build requires Git and internet access.

```sh
git clone --recursive https://github.com/yh-zero/go-zero-admin.git
cd go-zero-admin
docker compose up -d --build --wait
```

### Use a prebuilt release

1. Download `go-zero-admin-compose-*.tar.gz` and its `.sha256` file from the [latest release](https://github.com/yh-zero/go-zero-admin/releases/latest). If you cannot reach GitHub Container Registry, choose [`go-zero-admin-linux-amd64-*.tar.gz` with application images](ai_document/dev-guide.md#发布免编译部署包) and its checksum instead.
2. Verify the checksum, extract the archive into a new directory, and open a terminal there. For the bundle with images, run `docker load -i images.tar`.
3. Run `docker compose up -d --wait`. Both packages require local or downloadable MySQL and Redis images.

### Sign in

Open [http://127.0.0.1:18080](http://127.0.0.1:18080). Enter the username `admin`, password `Admin@123456`, and the CAPTCHA shown on the page. The demo account is created on a fresh database for local use only. Change its password before deployment.

The UI and linked guides are in Simplified Chinese.

| To try | How to enable it |
| --- | --- |
| File management and avatars | [Enable file storage](ai_document/dev-guide.md#基础后台演示) with RustFS. |
| AI workspace | [Connect Dify or RAGFlow](#connect-dify-and-ragflow). The extension adds `ai-rpc` and reuses MySQL. |
| App users, memberships, and multiple tenants | [Start the full platform](ai_document/dev-guide.md#完整平台开发栈). |

### Upgrading an existing database

MySQL initializes the schema automatically on an empty volume. Source builds and releases share the default Compose project name, `gozero-quickstart`, so even a fresh checkout can reuse an existing volume.

For a `v1.0.0` database, pause writes, [back up the database and verify the restore](ai_document/dev-guide.md#数据库备份), then [migrate once to `v1.0.1`](ai_document/dev-guide.md#数据库版本化迁移) (schema version 2 → 3). [Upgrade each tenant database separately](go-zero-admin/data/db/migrations/README.md#升级已有租户库).

**Never rerun the initialization SQL on an existing database.** If `schema_migrations` is missing or you ran unreleased migrations, [check the database baseline](go-zero-admin/data/db/migrations/README.md#升级前检查) before proceeding.

## Screenshots

**30-second tour** · Limit exports to a manager’s department, set up a tenant administrator, grant the sales team access to an AI assistant, and check a travel policy citation. The tour uses the local UI with simulated data and includes English and Chinese captions.

[![30-second demo of role permissions, tenant setup, AI app access, and source citations](ai_document/screenshots/demo.gif)](ai_document/screenshots/demo.gif)

These images show the full platform running locally with sample data. Select an image to enlarge it.

[![Dashboard with user, role, file, and audit summaries and recent activity](ai_document/screenshots/dashboard.jpg)](ai_document/screenshots/dashboard.jpg)

[![The sign-in cat covers its eyes during password entry and waves after sign-in](ai_document/screenshots/login-cat.gif)](ai_document/screenshots/login-cat.gif)

### Roles and data access

| Pages and actions | Separate scopes for viewing, editing, and exporting |
| --- | --- |
| [![Granting menu access and action permissions to a role](ai_document/screenshots/roles.jpg)](ai_document/screenshots/roles.jpg) | [![A manager has read-only access to user records in subdepartments](ai_document/screenshots/role-range.jpg)](ai_document/screenshots/role-range.jpg) |

| Departments and members | Menus and permissions |
| --- | --- |
| [![Department tree with managers and direct members](ai_document/screenshots/departments.jpg)](ai_document/screenshots/departments.jpg) | [![Menu hierarchy with page routes and actions](ai_document/screenshots/menus.jpg)](ai_document/screenshots/menus.jpg) |

### Connect Dify and RAGFlow

Use an existing Dify or RAGFlow instance, or [deploy one separately](ai_document/dev-guide.md#独立部署-dify-或-ragflow). [Configure `.env`](ai_document/dev-guide.md#ai-与邮件) alongside `compose.yaml`, then run this command there. Omit `--build` for prebuilt releases.

```sh
docker compose -f compose.yaml -f compose.ai.yaml up -d --build --wait
```

1. As a global super administrator, open **AI 应用 → 应用管理** (AI Apps → App Management).
2. Select **已有平台，开始接入** (Connect an existing platform) for the first connection. The wizard detects Dify form fields and lists RAGFlow assistants and datasets.
3. Enable the app and choose which roles can access it. Members also need the AI workspace menu and permission to use the workspace. Model calls may incur charges.

To connect multiple instances, open **平台连接 → 新增连接** (Platform Connections → Add Connection) for each one. Enter the API URL and key, then select **测试连接** (Test Connection) before saving. Public HTTPS endpoints work directly. Private network or HTTP endpoints must be on the server’s allowlist. Each Dify app needs its own API key.

| Connection wizard | Apps and role assignments |
| --- | --- |
| [![Selecting roles after the wizard identifies a Dify app](ai_document/screenshots/ai-wizard.jpg)](ai_document/screenshots/ai-wizard.jpg) | [![Managing Dify assistants, RAGFlow search, and question answering](ai_document/screenshots/ai-apps.jpg)](ai_document/screenshots/ai-apps.jpg) |

| Knowledge search and citations | Request history |
| --- | --- |
| [![AI workspace showing a RAGFlow search and its sources](ai_document/screenshots/ai-chat.jpg)](ai_document/screenshots/ai-chat.jpg) | [![Request status, latency, and reported token usage by app](ai_document/screenshots/ai-calls.jpg)](ai_document/screenshots/ai-calls.jpg) |

### App users and tenants

[![App user list with account reviews, deactivation, and device management](ai_document/screenshots/app-users.jpg)](ai_document/screenshots/app-users.jpg)

| App user details | Tenant provisioning |
| --- | --- |
| [![Profile, membership, and signed-in devices](ai_document/screenshots/app-user-details.jpg)](ai_document/screenshots/app-user-details.jpg) | [![Creating a tenant with its own identifier and initial administrator](ai_document/screenshots/tenants.jpg)](ai_document/screenshots/tenants.jpg) |

## Development and contributing

Start with the [runnable device management example](ai_document/module-example.md). It walks you through creating tables, generating an API, granting page access, and exporting CSV files.

Set up the [backend code generators](go-zero-admin/AGENTS.md) and [frontend dependencies](go-zero-admin-react/README.md#本地开发). Run the [development commands](ai_document/dev-guide.md#开发工具) from the repository root. On Linux and macOS, install PowerShell 7 for the scripts and replace `./dev.ps1` with `sh dev.sh`.

| Task | Command |
| --- | --- |
| Check the environment | `./dev.ps1 doctor` |
| Inspect running versions and database status | `./dev.ps1 status` |
| Create a separate copy with the device management example | `./dev.ps1 example device ../gozero-device` |
| Check API contracts, frontend types, and permissions | `./dev.ps1 check all` |
| Run backend and frontend checks, including contract checks | `./dev.ps1 verify all` |

Compare routine queries, overload, and recovery with 100,000 users and one million audit records on [2 cores and 4 GiB](ai_document/performance-2c4g.md) and [4 cores and 8 GiB](ai_document/performance-4c8g.md), or [reproduce the benchmarks](ai_document/performance.md).

Read [AGENTS.md](AGENTS.md) before contributing. If you use an AI coding assistant, see the [sample tasks and acceptance checklist](ai_document/module-example.md#ai-辅助开发). Include a summary of your changes and the checks you ran in your pull request.
