# go-zero-admin 开发手册

## 1. 开发环境与配置

### 宿主与容器配置

除特别说明外，路径和命令均以 **`go-zero-admin/` 后端目录**为准。

- 容器读取 `docker/etc/*.yaml`。宿主 API 使用 `application/admin/api/etc/admin.yaml`，RPC 使用 `application/<模块>/rpc/etc/<模块>.yaml`。修改后同步两套配置，涉及租户时还要核对模板。
- 本地密钥放在被忽略的配置或进程环境中，示例见 [.env.local.example](../go-zero-admin/.env.local.example)。Compose 的 `--env-file` 负责插值，服务通过 `env_file` 或 `environment` 接收变量。直接 `go run` 前需在当前终端设置变量，Go 进程不会自动读取 `.env.local`。

### AI 与邮件

演示栈将 AI 变量写入**仓库根目录或部署包目录**的 `.env`，按[扩展启动方式](#基础后台演示)启用 ai-rpc。完整平台默认包含 ai-rpc，继续使用 [`go-zero-admin/.env.local`](../go-zero-admin/.env.local.example)。修改配置后带原来的 Compose 文件重新执行 `up -d --wait`，仅 `restart` 不会重新加载环境。未配置上游时工作台为空。租户有独立配置，不共享平台密钥。

#### 后台管理连接

运维先为 ai-rpc 配置连接主密钥和实例标识。公网 HTTPS 可直接填写，使用 HTTP 或内网地址时还需配置允许列表。已有库先按[迁移说明](../go-zero-admin/data/db/migrations/README.md)升级。

| 变量 | 设置方式 |
|---|---|
| `AI_CONNECTION_KEY` | 随机生成 32 字节，以标准 Base64 编码。用于加密保存上游密钥，须与数据库分开安全备份。已有库恢复时使用原值 |
| `AI_INSTANCE_ID` | 1–64 字符的稳定部署标识，建议首次部署时生成 UUID。同一部署的所有副本共用，恢复时保留原值。更换标识后无法解密原连接 |
| `AI_ALLOWED_BASES` | 可选。用英文逗号分隔可信的完整 API 前缀，例如 `http://dify-entry/v1,http://ragflow-entry:9380/api/v1`。去掉末尾斜杠后精确匹配。HTTP 仅用于明确受信任的网络。预设地址也会出现在输入框的候选列表中 |

首次配置可用以下 Node.js 示例在**演示栈根目录**生成私有文件。完整平台把文件名改为 `.env.local`，在后端目录运行。文件已存在会拒绝覆盖。将地址改为 ai-rpc 可达的上游，只保留实际使用的地址。已部署环境请通过密钥管理工具合并所需变量，避免覆盖已有密钥。

```sh
node -e "
const { randomBytes, randomUUID } = require('node:crypto')
const lines = [
  'AI_CONNECTION_KEY=' + randomBytes(32).toString('base64'),
  'AI_INSTANCE_ID=' + randomUUID(),
  'AI_ALLOWED_BASES=https://dify.example.test/v1', ''
]
require('node:fs').writeFileSync('.env', lines.join('\n'), { flag: 'wx', mode: 0o600 })
"
```

1. 全局超级管理员进入「AI 应用 → 应用管理 → 平台连接 → 新增连接」，输入公网 HTTPS 地址或选择预设地址，再填上游 API Key。Dify 每个应用使用独立应用密钥。RAGFlow 可选 `auto` 探测，绑定前需确认协议，1.x 选 `v1`，旧接口选 `legacy`。点击「测试连接」可在保存前验证地址和密钥。Dify 读取应用信息，RAGFlow 读取一页数据集元信息（最多一条）。测试不创建连接、不运行工作流或调用模型。更换地址或平台后需重新输入密钥。
2. 在「已接入应用」选择应用并测试。Dify 支持对话和工作流，工作流的 `query` 来自用户问题。上游表单改变后重新同步，固定参数只填非敏感值。RAGFlow 对话选择助手，检索选择数据集。
3. 启用并授权角色，普通用户还需工作台菜单和使用权限。接入诊断只读上游元信息，可选成员和部门预检权限。表单变化时先核对固定参数，再手动同步。试用在自己的工作台提交，可能产生费用。用虚构问题验证追问与引用，失败时复制请求号，在授权范围内按日期和请求号查记录。断流后先重查原请求。
4. 更换后台保存的 API 密钥时无法证明上游应用身份未变。换密钥或切换协议后，相关应用会停用、清空角色，旧会话只读。请核实上游、重新启用并授权。详见[接口契约](api-contract.md#ai-应用)。

未预设的地址必须能从 ai-rpc 直接访问，域名的全部解析结果都须为公网地址。公网 HTTPS 不依赖预设列表，移除预设后仍可能可用。要停止访问，请停用连接。已保存的连接不能改地址，更换目标时请新增连接。

#### 可选调用限额与租户配置

在 ai-rpc 上设置下列环境变量，默认 0 关闭。可先试用每用户并发 2、每应用并发 10，再根据上游容量调整。

| 环境变量 | YAML | 作用 |
|---|---|---|
| `GOZERO_AI_USER_CONCURRENT` | `Limits.UserConcurrent` | 同一用户跨会话和部门的并发数 |
| `GOZERO_AI_APP_CONCURRENT` | `Limits.AppConcurrent` | 同一应用跨用户的并发数 |
| `GOZERO_AI_USER_DAILY` | `Limits.UserDaily` | 同一用户每天发起的上游调用次数，北京时间零点重置 |

全部关闭时不连接 Redis。启用时所有副本使用同一个稳定的 `AI_INSTANCE_ID` 和 Redis，不同部署不得共用同一标识和 Redis。宿主默认 `127.0.0.1:6379`，容器默认 `redis:6379`，可通过 `GOZERO_AI_REDIS_HOST` 和 `GOZERO_AI_REDIS_PASS` 覆盖。Redis 异常时拒绝新调用。请求在发送前失败会退还次数，已发出的请求即使取消或失败仍计数。异常退出的并发占用最多约 125 秒后失效。日限额依赖 Redis 保存计数，不用于财务结算。

通过 tenant-rpc 的 `GOZERO_TENANT_AI_ALLOWED_BASES` 预设新租户允许的地址，格式同平台。仅白名单非空时为新租户独立生成连接主密钥，备份时保留其配置快照。新租户的可选限额分别用 `GOZERO_TENANT_AI_USER_CONCURRENT`、`GOZERO_TENANT_AI_APP_CONCURRENT`、`GOZERO_TENANT_AI_USER_DAILY` 设置。已有租户快照不会自动更新。备份后按租户单独设置 `AllowedBases`、`Limits`，只为缺失项补独立 `ConnectionKey` 和 `InstanceId`，重建该租户的 ai-rpc 后做接入诊断，不覆盖已有密钥或标识。

#### 兼容静态连接和邮件

- 只使用环境变量时，以上三项可全部留空。Dify 同时设置 `AI_DIFY_URL` 和 `AI_DIFY_KEY`，RAGFlow 同时设置 `AI_RAGFLOW_URL` 和 `AI_RAGFLOW_KEY`。只填域名时分别补上 `/v1` 和 `/api/v1`，有路径时需填写完整前缀。静态连接在后台只读，切换上游请另建连接并重新授权。
- [容器](../go-zero-admin/docker/etc/ai-rpc.yaml)和[宿主](../go-zero-admin/application/ai/rpc/etc/ai.yaml)的 `Connections` 可增加不同名称的连接。使用旧版 RAGFlow 时设 `Legacy: true`。演示栈增加自定义变量需在本机覆盖文件中显式传给 ai-rpc。
- 完整平台仍从 `.env.local` 给 ai-rpc 加载自定义连接。app-rpc 只接收三项邮件变量。使用 SMTP 时请按[平台命令](#完整平台开发栈)带上 `--env-file .env.local`，或在进程中设置 `APP_SMTP_USERNAME`、`APP_SMTP_PASSWORD`、`APP_SMTP_FROM`。默认使用 `smtp.163.com:465` 隐式 TLS。更新后重建 app-rpc，真实发信前确认授权。

#### 独立部署 Dify 或 RAGFlow

已有可访问的 HTTPS 地址可以跳过本节。新部署只选需要的平台，按对应版本官方说明安装在仓库外，使用独立 Compose 项目名、卷和凭据。先检查占用的端口及上游各服务的对外映射，本机管理入口只绑定回环地址。上游版本对 Compose 和资源的要求可能高于本项目。

| 上游示例 | 安装后准备 | API 前缀示例 |
|---|---|---|
| [Dify 1.21.0](https://github.com/langgenius/dify/blob/1.21.0/docker/README.md) | 完成 `/install`，配置模型，发布应用并创建应用 API 密钥 | `https://dify.example.test/v1` |
| [RAGFlow v1.1.0](https://github.com/infiniflow/ragflow/blob/v1.1.0/README.md#-docker-deployment-prerequisites) | 确认 `/api/v1/system/healthz` 正常，配置嵌入和对话模型，创建数据集、助手与 API 密钥 | `https://ragflow.example.test/api/v1` |

在同一 Docker 主机上，容器内的 `127.0.0.1` 指向容器自身。可用独立网络仅连接信任的上游入口和 ai-rpc，避免将平台数据库或其他 RPC 加入上游网络。以下以 Dify 为例，先创建专用网络 `docker network create gozero-dify`，在 Dify 的 `docker/` 目录新建 `compose.link.local.yaml`。

```yaml
services:
  nginx:
    networks:
      default: {}
      link:
        aliases: [dify-entry]
networks:
  link: { external: true, name: gozero-dify }
```

Dify 启动命令在 `up` 前指定 `-f docker-compose.yaml -f compose.link.local.yaml`。在本项目的演示栈根目录或完整平台后端目录另建 `compose.link.local.yaml`。

```yaml
services:
  ai-rpc:
    networks: [default, link]
networks:
  link: { external: true, name: gozero-dify }
```

在原启动命令的 `up` 前追加 `-f compose.link.local.yaml`，将连接前缀设置为 `http://dify-entry/v1`。若接入 [RAGFlow CPU 版](https://github.com/infiniflow/ragflow/blob/v1.1.0/docker/docker-compose.yml)，同理改用独立网络 `gozero-ragflow`，上游文件为 `docker-compose.yml`，服务为 `ragflow-cpu`，保留其原网络 `ragflow`，别名用 `ragflow-entry`，前缀为 `http://ragflow-entry:9380/api/v1`。两个上游同时使用时给网络分别命名。

升级前备份各平台自己的数据和配置，保留项目名、覆盖文件与数据卷。先验证上游，再测试本系统的连接和应用。若向量化提示非公网地址，核对容器 DNS 和代理的 Fake IP 设置，保留地址和证书校验。

### 数据初始化

新库用[完整初始化 SQL](../go-zero-admin/data/db/init/mysql-all.sql) 建表并导入种子。脚本先写入目标版本和 `dirty=true`，全部成功后才清除 dirty。首次导入中断时先查 MySQL 错误，排除原因后仅在确认可重建的开发库重新完整导入。生成 model 时按[后端规范](../go-zero-admin/AGENTS.md)准备新开发库，禁止重置现有业务库。

### 数据库版本化迁移

已有库不会随服务启动自动升级。从 `v1.0.0`（数据库版本 2）升级到 `v1.0.1`（数据库版本 3）时，按[迁移说明](../go-zero-admin/data/db/migrations/README.md)核对来源、暂停写入并备份，每个库执行一次 `up`。平台升级不覆盖租户，须[逐个升级已有租户库](../go-zero-admin/data/db/migrations/README.md#升级已有租户库)。

**用过未发布迁移的旧开发库（版本 3～16）不能直接升级或复用，即使同为版本 3。** 需要保留数据时先备份，在隔离副本上单独核对和迁移。不要用 `force` 改版本号。

迁移命令默认为只读 `status`。`up` 自动检查版本、迁移脚本和权限策略。升级后核对 `schema_migrations` 只有一条记录、版本等于运行镜像的 [RequiredVersion](../go-zero-admin/pkg/dbschema/ready.go) 且 `dirty=false`。平台和租户的[就绪检查](api-contract.md#健康与审计)还要求 `ai_connection` 表存在。

### 审计、导出和通知保留期

基础后台和完整平台都可在 Compose 项目环境文件中设置以下变量，或直接配置 admin-rpc 的 YAML。环境变量优先，默认均为 0，保留全部历史。正值会在 admin-rpc 启动后开始清理，启用前先备份并确认保留要求。同一库的各实例保持一致，修改环境后重新创建 admin-rpc。每条删除语句都会核对上述数据库就绪条件，不满足时不删除。

接入外部 MySQL 或运行集成测试时，核对连接的 `loc` 与数据库会话时区，避免登录锁定和保留期判断出现时间偏差。项目默认用上海时区，可用 `SELECT @@session.time_zone, NOW(), UTC_TIMESTAMP()` 核对当前连接。

| 变量 | YAML | 清理范围 | 默认每批 |
|---|---|---|---|
| `GOZERO_AUDIT_RETENTION_DAYS` | `Audit.RetentionDays` | 按事件时间清理审计记录（含安全事件） | 1000 条 |
| `GOZERO_EXPORT_RETENTION_DAYS` | `Export.RetentionDays` | 按完成时间清理成功、失败的导出任务和 CSV 正文，过期即不可见 | 10 条 |
| `GOZERO_NOTIFICATION_RETENTION_DAYS` | `Notification.RetentionDays` | 清理已过期或已下线的通知及其已读记录 | 100 行 |
| `GOZERO_AI_CONTENT_RETENTION_DAYS` | `AiRetention.ContentDays` | 按调用时间清除本地问题、回答和引用，更新标题或移除空会话 | 50 条 |
| `GOZERO_AI_CALL_RETENTION_DAYS` | `AiRetention.CallDays` | 按调用时间清除调用明细，保留尚未到期的消息所需字段 | 50 条 |

AI 两个保留期独立设置，如正文 90 天、调用明细 365 天。均到期后只保留主键和请求号用于防止重复执行。清理只影响本地，外部平台的会话和数据保留须单独配置。先升级全部 ai-rpc 再启用清理。`AiRetention.CleanupIntervalSeconds` 默认 3600，`CleanupBatchSize` 最大 100。日志的 scanned 表示按时间和主键续查的行数，离线回填早期数据后重启 admin-rpc 以重新扫描。

审计表同时提供登录检测历史。正数保留期必须至少为 `Security.AbnormalLoginLookbackDays`（默认 30 天）和 7 天提醒窗口中的较大值，否则 admin-rpc 在启动清理前报错。升级前检查已有的短保留期设置。导出保留期独立设置，按完成时间从旧到新清理。

通知的保留期从已发布通知的过期时间或已下线通知的最后更新时间起算。未到发布时间、软删除、草稿及仍有效的通知不清理，无过期时间且仍在发布的系统通知也会保留。已读记录与通知共用单批行数上限，先清已读，再删没有剩余已读记录的通知。租户使用各自的 admin-rpc 配置，不继承平台的保留期。

分别在 `Audit`、`Export`、`Notification` 下用 `CleanupIntervalSeconds`（默认 3600，最小 60）和 `CleanupBatchSize` 调整频率与批量。保留期最大 365000 天，单批上限分别为 10000、100 和 1000。满批后间隔 1 秒继续，日志连续出现 `full_batch=true` 表示可能有积压。检查 `retention cleanup failed` 和数据库负载。删除记录不会立即缩小数据文件。

### 数据库备份

源码用户在根目录按目标选择 `demo` 或 `platform`。先停写并保留 MySQL，确认本机有 `mysql:9.7` 镜像，执行下列命令。后一条路径替换为前一条打印的文件名。

```powershell
./dev.ps1 db backup --target platform
./dev.ps1 db verify-backup --file "<备份目录>/database.sql"
```

工具只读取已核实的本机 Compose 项目内的 `gozero_admin`，在被 Git 忽略的 `.tmp_local_db_backups/` 下新建独立目录。保存完整明文 SQL 和记录来源、UTC 时间、版本、表清单、关键行数及 SHA256 的 `manifest.json`。保管好两份文件和独立的配置备份，不要把该目录当作可清理缓存。

只对可信来源的备份执行验证。校验和用于检测损坏。恢复在断网且未挂载宿主目录的临时 MySQL 内完成，对照 MySQL 版本、数据库默认排序规则、框架和业务迁移、表清单及六张关键表的行数，检查角色菜单和菜单接口关联，随后删除临时容器及匿名卷。旧清单缺少排序规则时跳过该项。该步骤不覆盖原库。租户数据库、对象存储、AI 密钥与上游数据需另行备份及验证。

1. 用一致性快照导出完整运行库原始 SQL，保留历史文件，记录来源、时间和校验值；不要用初始化 SQL 代替备份。
2. 在独立空环境恢复并核对关键表和关联，停止业务进程，避免真实邮件或模型调用。
3. 公开交付遵守[安全基线](../AGENTS.md#7-安全基线)；恢复验证和实际推送结果分别记录。

### AI 本地开发免图形验证码

本机联调可复制 `docker/etc/admin-rpc.yaml` 为 `docker/etc/admin-rpc.ai-dev.local.yaml`，将副本中的 `Captcha.Enabled` 改为 `false`，再创建被忽略的 `docker-compose.ai-dev.local.yaml`：

```yaml
services:
  admin-rpc:
    volumes:
      - ./docker/etc/admin-rpc.ai-dev.local.yaml:/app/etc/admin.yaml:ro
```

该覆盖只用于本机开发，保留有效凭据、会话和服务端权限校验；专项验证验证码时使用标准配置。

## 2. 构建、启动与就绪检查

### 从源码统一管理本机开发栈

在仓库根目录使用 `./dev.ps1`，在 Linux 或 macOS 上将命令前缀换成 `sh dev.sh`。后端目录也可用 `go run ./pkg/cmd/dev`。先核对目标，再选择恢复或构建。免编译发布包沿用下文的 Compose 命令。

| 命令 | 行为 |
| --- | --- |
| `./dev.ps1 status` | 只读检查演示和平台两栈。追加 `--target demo` 或 `--target platform` 选择一栈，`--json` 输出结构化结果 |
| `./dev.ps1 up demo` | 恢复已有演示容器及原有扩展，保留镜像和配置，不拉取、不构建、不重建 |
| `./dev.ps1 up demo --build --files --ai` | 显式构建并更新演示容器。首次启动基础版只需 `--build`，文件与 AI 扩展可按需添加。移除扩展见[基础后台演示](#基础后台演示) |
| `./dev.ps1 up platform` | 恢复完整平台的容器。首次构建或更新时加 `--build`，先交叉编译后端。平台已含文件与 AI 服务，另开终端按[前端指南](../go-zero-admin-react/README.md#本地开发)启动 Vite |
| `./dev.ps1 stop demo` 或 `./dev.ps1 stop platform` | 仅停止对应项目的容器，保留数据卷、网络、宿主 Vite 和独立上游 |
| `./dev.ps1 upgrade plan --target platform` | 以当前检出为目标，列出运行版本、服务差异、数据库兼容性、配置与备份风险。演示库改用 `--target demo`。只读，不构建、不迁移 |

工具使用本机 Docker 的 `gozero-quickstart` 和 `gozero-platform`，核对项目工作目录、已加载的 Compose 文件、实际挂载和卷归属。演示栈沿用根目录环境，平台若有 `.env.local` 会传给 Compose。已有项目沿用已识别的扩展、验证码和 `compose.link.local.yaml` 覆盖。首次启动平台会使用已存在的[本机开发覆盖](#ai-本地开发免图形验证码)。自定义项目、未知覆盖文件、同名项目来自其他目录或只剩旧数据库卷时，先按原启动参数确认工作区和卷，勿通过删除数据卷解除冲突。

`up` 先检查端口，必要时单独启动 MySQL，再核对框架版本、dirty、结构标记和[业务迁移](../go-zero-admin/data/db/business/README.md)。仅空卷随 MySQL 初始化。预检失败会保留已启动的 MySQL 供排查，不启动后续应用。已有库按[升级说明](../go-zero-admin/data/db/migrations/README.md)停写、备份、验证恢复并逐库执行迁移预检。计划不会替代 SQL、授权冲突和各租户库的实际检查。

状态中的源码来自当前 Git 检出，镜像 ID 和 OCI 版本标签来自实际容器。旧镜像缺少标签时显示 `unknown`，无法由源码或 `/ready` 推断版本。工具检查实际回环端口的 `/ready` 及平台宿主 `5999/ping`，后者仍需核对 Vite 代理目标。AI 仅展示网络连接，不请求上游。JSON 中的 `null` 表示对应就绪或数据库状态无法确认。

### 基础后台演示

在**发布包解压目录**或**仓库根目录**按[快速开始](../README.md#快速开始)启动。两者默认使用同一个项目名 `gozero-quickstart`，更换目录不会隔离数据。首次启动会在空卷中导入初始化 SQL。已有卷须先按[数据库版本化迁移](#数据库版本化迁移)升级。不要将两个版本同时连接到同一卷。

- [基础版](../compose.yaml)启动 Web、API、admin-rpc、MySQL、Redis。源码模式用 `docker compose up -d --build --wait`，发布包去掉 `--build`。
- [文件扩展](../compose.files.yaml)增加 file-rpc、RustFS 和一次性存储初始化，启用文件管理与头像，已有文件随原卷保留。启动命令为 `docker compose -f compose.yaml -f compose.files.yaml up -d --build --wait`。
- [AI 扩展](../compose.ai.yaml)只增加 ai-rpc，使用现有 MySQL。按[配置说明](#ai-与邮件)准备连接，执行 `docker compose -f compose.yaml -f compose.ai.yaml up -d --build --wait`。同时启用文件请在 `up` 前追加 `-f compose.files.yaml`。基础版默认设置 `GOZERO_DISABLE_AI_SERVICE=true`，隐藏 AI 菜单并拒绝 AI 请求。
- 后续命令沿用同一组文件。移除扩展前，使用原始组合执行 `down`，不要加 `-v`，再按新组合启动并刷新浏览器。
- 独立部署时在 API 和 admin-rpc 同时省略 `FileRpc` 或设置 `GOZERO_DISABLE_FILE_SERVICE=true`。关闭后只隐藏头像绑定，仍可修改其他资料，删除已绑定头像的用户需重新启用文件服务。完整平台和租户栈仍默认配置文件服务。

[演示 Web](../go-zero-admin/docker/quickstart/nginx.conf) 对带哈希的静态产物缓存一年，入口 HTML 和未版本化资源每次重新验证。大于等于 1 KiB 的 JS、CSS、WASM 等按请求启用 gzip。API 和流式响应不使用这组规则。

演示镜像通过 Compose 服务名直连 RPC，使用 go-zero 的 `no_k8s` 编译标签。需要 Kubernetes 服务发现时请使用常规后端构建。Nginx 使用 4 个工作进程，复用 API 连接并通过 Docker DNS 跟踪地址变化。MySQL 保留性能监控，语句摘要容量为 5000，日志缓冲为 32 MiB。Redis 保留原持久化策略。可在启动前按实际负载调整以下参数，完整平台和租户栈不注入这些演示默认值。

| 环境变量 | 演示默认值 | 调整依据 |
|---|---|---|
| `GOZERO_DEMO_BUFFER_POOL` | `128M` | MySQL InnoDB 缓冲池。缩小前先测大表查询和导出时的磁盘读取及延迟 |
| `GOZERO_MYSQL_MAX_OPEN_CONNS` / `GOZERO_MYSQL_MAX_IDLE_CONNS` | `32` / `32` | admin-rpc 的 MySQL 最大连接和空闲连接。空闲数不能超过最大值，两项均为 0 时沿用 go-zero 默认值。调大时给 file-rpc、迁移和健康检查保留余量 |
| `GOZERO_DEMO_REDIS_IDLE` | `32` | API 与 admin-rpc 各自的会话 Redis 空闲连接上限，设置为 0 恢复客户端默认值。会话有效期和活跃连接策略不变 |
| `GOZERO_DEMO_API_MEMORY` / `GOZERO_DEMO_RPC_MEMORY` / `GOZERO_DEMO_FILE_MEMORY` / `GOZERO_DEMO_AI_MEMORY` | API 为 `96MiB`，三个 RPC 各为 `128MiB` | 各进程的 Go 运行时软内存限制 `GOMEMLIMIT`，容器总用量可能更高。并发导出或上传时若 GC 开销上升可调大或设为 `off` |

打开 <http://127.0.0.1:18080/ready>，确认 `code=200` 且 `result.ready=true`，再按[快速开始](../README.md#快速开始)登录。端口冲突时设置 `GOZERO_DEMO_PORT` 或 `GOZERO_DEMO_STORAGE_PORT` 后重新启动。`docker compose stop` 保留数据卷。

### 发布免编译部署包

[CI](../.github/workflows/ci.yml) 在推送 `v主版本.次版本.修订号` 标签时运行发布任务，也支持 `-rc.1` 等预发行后缀。同一标签串行执行。CI 在推送镜像前和创建 Release 前核对标签指向、正式发布和草稿，拒绝覆盖已有版本。每次构建分别给 core、web、migrate、files、ai 使用带运行编号和重试次数的候选标签。基础版启动只需要 core、web 两个应用镜像，文件与 AI 扩展分别使用 files 与 ai。

独立运行器以匿名身份按摘要从 GHCR 拉取镜像，核对校验值，分别解压两种部署包并验证基础版、文件和 AI 扩展，全部通过后才创建 Release。若首次推送的镜像包为私有，发布会中止，确认五个包可公开后将可见性设为公开再重跑。失败重跑会生成新候选，清理历史候选前确认没有已发布的部署包引用对应摘要。

- `go-zero-admin-compose-*.tar.gz` 只含运行配置、初始化及迁移 SQL 和固定摘要的镜像引用，需要能拉取对应的 GHCR 镜像。
- `go-zero-admin-linux-amd64-*.tar.gz` 另含同一批应用镜像，须先执行 `docker load -i images.tar`。五个应用镜像只从本地加载，不访问 GHCR。两种方式均需预备或拉取 MySQL、Redis 和可选的 RustFS。Dify 和 RAGFlow 独立部署。

### 完整平台开发栈

在 **`go-zero-admin/`** 使用[平台栈](../go-zero-admin/docker-compose.yml)。准备 Docker Compose 2.24+ 和 [go.mod](../go-zero-admin/go.mod) 指定的 Go 工具链。首次运行按示例创建 `.env.local`，在同一 PowerShell 终端设置参数。

```powershell
$composeArgs = @('--env-file', '.env.local', '-f', 'docker-compose.yml')
# AI 本地开发且已创建验证码覆盖文件时追加：
# $composeArgs += @('-f', 'docker-compose.ai-dev.local.yaml')
```

从[宿主调试](#宿主单服务调试)切回容器前先停掉宿主 API 和 RPC。已有镜像与配置未变时，直接恢复已有栈。

```powershell
docker compose @composeArgs up -d --no-recreate --no-build --pull never --wait
```

常驻服务使用 `restart: unless-stopped`，Docker Desktop 重启后手动停止的容器仍保持停止。一次性 `migrate` 不自动重启。`--no-recreate` 保留原容器配置。只更新重启策略可用 `docker update --restart unless-stopped <容器名>`。重建依赖容器可能使 MySQL、Redis 或 RustFS 短暂中断。

首次构建或源码更新时，先用[构建脚本](../go-zero-admin/data/scripts/build-images.ps1)交叉编译 Linux 二进制到 `docker/.build/`。[平台 Dockerfile](../go-zero-admin/docker/Dockerfile) 直接复制这些产物。若需[升级已有库](#数据库版本化迁移)，编译后先完成迁移，再启动平台。

#### 编译后端

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File ./data/scripts/build-images.ps1
if ($LASTEXITCODE -ne 0) { throw "后端编译失败" }
```

#### 启动平台

```powershell
docker compose @composeArgs up -d --build --wait
if ($LASTEXITCODE -ne 0) { throw "Compose 启动失败" }
```

另开终端，按[前端本地开发](../go-zero-admin-react/README.md#本地开发)安装依赖、启动 Vite 并核对代理。

### 就绪检查

```powershell
$ready = Invoke-RestMethod -Uri 'http://127.0.0.1:7001/ready' -TimeoutSec 15 -ErrorAction Stop
if ($ready.code -ne 200 -or -not $ready.result.ready) { throw "平台 API 尚未就绪" }
```

再打开 <http://127.0.0.1:5999/login>，使用正常凭据登录并检查获授权页面。AI 本地模式下 `/v1/sys/auth/captcha` 应返回 `enabled=false`。核对实际配置挂载和二进制版本，不能仅凭容器启动判断最新代码已验收。

### 宿主单服务调试

宿主 API 和容器 API 都占用 `7001`，两套 RPC 共用 MySQL、Redis 和策略缓存。先在后端目录用[平台参数](#完整平台开发栈)停止容器应用，连同依赖 `platform-api` 的 nginx 一起停止，避免上游不可用时循环重启。以下以调试 admin-rpc 为例。

```powershell
docker compose @composeArgs stop api admin-rpc app-rpc file-rpc ai-rpc tenant-rpc nginx
docker compose @composeArgs up -d mysql redis rustfs
go run ./application/admin/rpc -f application/admin/rpc/etc/admin.yaml
```

宿主 API 默认连接宿主 `6001/6003`。确保 admin-rpc 能加载策略、文件操作能访问 file-rpc，端口不要与现有 Compose 冲突。

### 可观测端点（DevServer）

各服务配置启用了 go-zero 的 `DevServer`，在独立端口提供指标、健康检查和 pprof（配置见各 `etc/*.yaml` 的 `DevServer` 段）：

| 服务 | 端口 |
|---|---|
| admin-api | 6061 |
| admin-rpc | 6062 |
| app-rpc | 6063 |
| file-rpc | 6064 |
| ai-rpc | 6065 |
| tenant-rpc | 6066 |

- [宿主配置](#宿主与容器配置)只绑定 `127.0.0.1` 并开启 pprof。容器配置监听容器网络、关闭 pprof，Compose 不发布这些端口。
- `/metrics` 是 Prometheus 文本格式；`/healthz` 返回 `OK`；`/debug/pprof/` 仅宿主配置可用，例如 `go tool pprof http://127.0.0.1:6062/debug/pprof/heap`。
- 各服务端口不同，宿主同时运行多个服务不会互相冲突。
- 未写 `DevServer` 段时该端点不启动：go-zero 对未出现的 optional 结构体不填默认值，必须显式配置。
- 启用后 go-zero 的请求指标开始采集（`http_server_requests_*`、`rpc_server_requests_*`），按路由、方法、状态码惰性创建，没有请求经过的服务暂时看不到这些指标。

### 指标采集与看板（可选）

[观测栈](../go-zero-admin/docker-compose.observability.yml)独立启动，复用平台网络 `gozero-platform_default`。先启动平台容器，再在被忽略的 `docker/observability/grafana.local.env` 中单独设置 `GF_SECURITY_ADMIN_PASSWORD`，勿传入整份 `.env.local`。该值仅用于空卷初始化，已有实例请在 Grafana 界面改密。

```powershell
docker compose -f docker-compose.observability.yml up -d
```

- 打开 [Prometheus](http://127.0.0.1:9090)、[Alertmanager](http://127.0.0.1:9093) 或 [Grafana](http://127.0.0.1:3000)（账号 `admin`）。
- Prometheus 每 30 秒按[服务名和端口](../go-zero-admin/docker/observability/prometheus.yml)采集，保留 15 天。宿主调试时容器无法采集回环地址，会持续触发 `ServiceDown`，可用 `docker compose -f docker-compose.observability.yml stop` 暂停观测并保留数据。
- Prometheus 未启用 HTTP 重载。修改采集配置或规则后执行 `docker compose -f docker-compose.observability.yml up -d --force-recreate prometheus`。

#### 告警

HTTP 和一元 RPC 的 P95 使用 [自定义直方图](../go-zero-admin/pkg/observability/latency.go) `gozero_admin_request_duration_ms_bucket`。go-zero 原生 HTTP、RPC 的最大有限桶分别为 1 秒、5 秒，自定义桶扩展至 120 秒。采集沿用 go-zero 的 Prometheus 开关和 `/metrics` 入口。升级时先更新 API 和各 RPC，确认出现新指标后再更新告警规则与 Grafana 面板。

| 请求分组 | P95 告警阈值 |
| --- | --- |
| 普通 HTTP | 3 秒 |
| App HTTP | 5 秒 |
| 普通上传和表单上传 | 15 秒 |
| 租户 HTTP | 30 秒 |
| admin-rpc、ai-rpc | 1 秒 |
| app-rpc、file-rpc | 5 秒 |
| tenant-rpc | 30 秒 |

HTTP 按注册的路由模板分组，AI、流式和下载接口不计入普通 HTTP 告警。AI 对话流沿用独立的平均耗时告警。P95 使用最近 5 分钟数据，持续超过阈值 5 分钟触发。修改阈值时，保留对应的有限桶和更大的有限桶，并同步规则测试。

ai-rpc 的 `gozero_admin_ai_duration_ms` 从 RPC 收到请求计时，first 统计首段非空正文成功发出，complete 统计已认领请求完成结算的耗时。`gozero_admin_ai_calls_total` 按业务结果统计，`gozero_admin_ai_inflight` 表示当前在途数，`gozero_admin_ai_tokens_total` 只累计已知用量。每个实例最近 5 分钟至少 10 个对应样本且持续 5 分钟满足条件时，首字 P95 超过 5 秒或异常率超过 10% 会告警。异常包含失败、超时与未知，分母排除主动取消。

改动[告警规则](../go-zero-admin/docker/observability/prometheus.rules.yml)后运行以下测试。

```powershell
$dir = (Resolve-Path 'docker/observability').Path
docker run --rm --entrypoint promtool -v "${dir}:/work:ro" -w /work prom/prometheus:v3.16.0 test rules prometheus.rules.test.yml
```

- 常规业务拒绝返回 HTTP 200。查看业务失败时，按 `code` 和 `source` 分组查询 `gozero_admin_api_errors_total`。API 识别出的 RPC 熔断和降载会同时计入 HTTP 503 和 `gozero_admin_api_errors_total{code="503",source="rpc_transport"}`。框架在 HTTP 入口直接返回的 503 不经过业务错误出口，具体原因需结合日志排查。
- `RpcTransportErrorHigh` 统计一元 RPC 服务端的 gRPC 状态码 4、8、13、14。业务码 500、505 映射为 `Internal(13)`，504 映射为 `DeadlineExceeded(4)`，都会计入该告警。常规业务拒绝使用 `Unknown(2)`，请求取消使用 `Canceled(1)`，两者均不计入。
- **默认不发送通知**。告警只在 Alertmanager 界面与 API 可见。要外发通知，将 `docker/observability/alertmanager/alertmanager.yml` 复制为同目录下已被 Git 忽略的 `alertmanager.local.yml`，配置邮件或 webhook 接收端，再执行 `docker compose -f docker-compose.observability.yml up -d --force-recreate alertmanager`。

## 3. 日常开发与验证流程

### 开发工具

在源码根目录运行 `./dev.ps1 help` 或 `sh dev.sh help`。下表省略该前缀，也可在后端目录用 `go run -mod=readonly ./pkg/cmd/dev` 调用同一[工具](../go-zero-admin/pkg/cmd/dev)。生成和自检复用项目脚本。Linux、macOS 需要 PowerShell 7（`pwsh`），Windows 可用 PowerShell 5.1，性能测量使用 `pwsh`。前端先在 `go-zero-admin-react/` 执行 `pnpm install --frozen-lockfile`。

| 命令 | 用途 |
|---|---|
| `doctor` | 核对框架、工具版本、子模块、API 定义与 Compose 配置。可限定 `backend`、`frontend` 或 `docker`。免编译体验可跳过 |
| `example device ../gozero-device` | 生成[设备管理副本](module-example.md)，运行隔离数据库测试与前端类型检查 |
| `gen api`、`gen rpc admin` | 按[生成规范](../go-zero-admin/AGENTS.md#2-生成入口与文件边界)先改定义。RPC 漏注册或重复注册会报错 |
| `gen all rpc:admin api` | 校验所有参数后按指定范围依次生成 RPC、API、Swagger 和客户端说明。可指定多个 RPC，省略范围或重复指定会拒绝执行 |
| `gen model admin sys_user` | 进程变量 `MODEL_DSN` 指向导入本版完整 SQL 的隔离开发库，库名必须为 `gozero_admin`，末尾不带查询参数。勿使用运行库 |
| `check` | 在临时副本比对 API、Swagger 和全部 RPC。追加 `api` 或 `rpc` 可限定范围。`check models` 单独运行，要求上述隔离库 |
| `spec` | 从 Swagger 生成本地 `data/api/generated/client.json`，补充鉴权、统一响应、就绪失败、SSE、CSV 和上传。定义更新后用 `gen swagger` 同时更新两份文件 |
| `permissions plan product` | 预览菜单、按钮、接口和映射，未定义的模块按设备示例推演。不写 SQL 或授予角色权限 |
| `check contract`、`check permissions` | 检查[客户端调用和权限关联](../go-zero-admin-react/README.md#参与开发)。`check all` 合并两者与生成物比对，不连接数据库 |
| `build api admin-rpc` | 编译指定 Linux 服务到 `docker/.build/`，省略目标构建全部，不重启服务 |
| `db status` | 读取宿主迁移配置或进程 `MYSQL_DATASOURCE`，先确认目标。可换为 `preflight` 或 `audit`，业务库用 `status -business` 和 `preflight -business` |
| `verify`、`verify all` | 前者运行后端自检，后者追加 `pnpm verify`、前端行为测试与 `check all`。全量 Go 测试和 Docker 验收另行执行 |

从旧缓存命名升级时，先暂停旧版写入实例，更新 admin-rpc 和使用相同缓存键的租户管理服务后再恢复写入。新版只读写新键，相关数据变更同时失效旧键。框架迁移前用 `preflight` 检查历史固定 ID 占用，已有库可运行 `audit` 复核；二次开发表按[独立业务迁移](../go-zero-admin/data/db/business/README.md)维护。

### 验证与性能基准

在根目录用 `./dev.ps1 bench quick` 开始。`database` 使用隔离数据库，`docker` 测整栈，`full` 串联数据库与整栈。输出及比较命令见[实测报告](performance.md)。下面是底层基准及造数方式。

在后端目录用 PowerShell 7 运行 `./data/scripts/benchmark.ps1 -Samples 50` 测内存授权和本机 HTTP。追加 `-Database` 会创建临时 MySQL 和 Redis，测并发登录、会话拒绝、身份、菜单、部门、用户分页、带数据范围的详情、用户主键缓存命中、审计写入与批量读取，并单独测 1 万行 CSV 编码。脚本结束时清理容器及匿名卷。

登录基准由最多 8 个协程直接调用 RPC 登录逻辑，每个临时账号和 IP 只尝试一次，保留真实限流、密码校验和会话签发。并发登录的 P95 按单次请求耗时计算，`ns/op` 按总耗时除以请求数计算。用户列表测超级管理员的第一页，详情实时校验数据范围，另测主键缓存命中。

用 `-Database -Users 10000 -Departments 100 -AuditRows 1000000` 追加样本，按需将用户增至 10 万或 100 万、部门增至 1000、审计增至 1000 万。审计默认准备 256 行，指定正数时从该批样本中选取最多 1 万行供导出，按独立模块读取并核对行数，排除写入基准产生的记录。

任一样本规模参数大于零时 MySQL 从内存盘切换至磁盘卷，先确认 Docker 可用空间。脚本报告造数与运行前后的 InnoDB 表空间文件字节数，不含日志。比较版本时固定硬件、工具版本、存储方式、数据规模和样本数，保留 P95、SQL 或 Redis 调用次数及内存分配量。单机结果不能代表生产吞吐。

按[验证阶段](../AGENTS.md#9-任务完成定义)选择[后端验收](../go-zero-admin/AGENTS.md#6-验证)和[前端回归](../go-zero-admin-react/README.md#参与开发)，提交前执行[对应端自检](../AGENTS.md#6-提交与交付规范)。

- 在仓库根目录运行 `node .github/scripts/test-migrations.mjs`，追加 `--check-models` 同时核对全部生成模型。脚本通过 Docker 启动临时 MySQL 和 Redis，默认使用随机本机端口，导入完整初始化 SQL，按包串行测试后清理。空包、跳过或失败均报错。新增依赖相同环境的包需加入[脚本清单](../.github/scripts/test-migrations.mjs)。
- 追加 `--with-ai` 在同一套隔离 MySQL 上运行 AI 应用授权、会话和调用记录测试。测试上游为本地 HTTP 桩。
- 给[浏览器验收](module-example.md#真实浏览器验收)命令追加 `--measure`，对比前先拉取 MySQL 和 Redis 镜像。空卷启动计时排除构建，包含缺失镜像拉取、数据库初始化和健康探测。两条测量日志附带 JSON，记录就绪、空闲、登录预热和请求期间的 `docker stats` 内存快照（MiB）。默认空闲 10 秒，设置 `GOZERO_MEASURE_IDLE_SECONDS=1800` 可观察半小时。登录前会用本地验证码覆盖重建 admin-rpc。在相同机器、交换空间和负载下比较，单次采样不能代表峰值。
- 测量脚本对个人资料、菜单、未读数、用户列表各预热一次，再并行请求 50 轮，每轮间隔 100 ms，逐接口计算 P95。镜像按 `docker image inspect .Size` 统计字节数，完整有序文件层相同的镜像只取较大值。该值受 Docker 存储后端影响，不能直接当作实际占用磁盘或网络传输量。
- 测量时还会在临时文件版通过 multipart 并发上传两个 10 MiB 私有文件，通过 JSON 上传一个 10 MiB 私有文件，核对大小和 SHA-256，并验证 multipart 超限 1 字节时的错误原因。文件版和迁移工具的体积不计入基础版。
- 并发回退使用同一临时 MySQL 的两个连接，基础后台仍只需一个 MySQL 实例。
- `GOZERO_AI_TEST_DSN` 只指向隔离实例。调用状态不确定时，用原请求号查询结果，勿自动重放。

## 4. 常见故障排查

以下 Compose 命令在后端目录使用启动时的 `$composeArgs`。

| 症状 | 定位与复验 |
|---|---|
| API 循环退出 | 查看 `docker compose @composeArgs logs --tail 50 api admin-rpc`，核对 RPC、MySQL、Redis 和策略加载；RPC 容器全部 Exited 时先 `docker compose @composeArgs up -d` 拉起依赖再观察；恢复后访问 `/ready`。 |
| Nginx 返回 502 | 核对 Host 和上游地址，先 `nginx -t`，成功后 `nginx -s reload`，再以 `Host: localhost` 访问代理 `/ready`。 |
| 端口占用或结果来自旧版本 | 用 `netstat -ano` 和 `docker compose @composeArgs ps` 核对 PID、映射和 Vite 代理目标，只操作本项目实例。 |
| 新 RPC 报 `unknown service` | 核对端点、模块 main 的服务注册和生成脚本告警，重新构建运行产物。 |
| 改库后仍读到旧记录或权限 | 核对记录 ID、缓存键和授权通知，精确失效后重新读取。 |
| AI 或 SMTP 配置无效 | 核对宿主/容器配置、环境变量及容器是否重新创建；诊断输出不要打印密钥。 |
| SQL 中文异常 | 使用 UTF-8 原始文件，复制到容器后以 `--default-character-set=utf8mb4` 从文件导入，避免 PowerShell 管道转码。 |

网络迁移按实际代理 IP/CIDR 调整子网、地址池和固定代理，运行[网络校验脚本](../go-zero-admin/data/scripts/verify-network.ps1)。上传超时依次核对对象存储、file-rpc、API 的 FileRpc 客户端、上传路由和浏览器预算。其他 go-zero 生成问题见[官方排障](../.ai-context/zero-skills/troubleshooting/common-issues.md)。
