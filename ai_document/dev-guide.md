# go-zero-admin 开发手册

## 1. 开发环境与配置

### 配置双套制

- 容器读取 `docker/etc/*.yaml`，宿主调试读取 `application/<模块>/etc/*.yaml`。修改后同步两处；租户配置还需核对模板。Go 进程不自动读取 `.env.local`，Compose 的 `--env-file` 只负责编排插值。
- 本地密钥放在被忽略的配置或进程环境中，公开主线不提交真实凭据。示例配置见后端 `.env.local.example`。

### AI 与邮件

- 聊天默认使用 `AI_DEEPSEEK_KEY`，知识库 Embedding 使用独立的 `AI_QWEN_KEY`。SMTP 使用 `.env.local` 中的账号、授权码和发件地址，默认 `smtp.163.com:465` 隐式 TLS。修改后重新创建对应服务。
- 模型和真实邮件可能产生费用或外部副作用，必须按任务授权执行；未配置时使用降级或返回不可用，不伪造成功。

### 数据初始化

新库以 `data/db/init/mysql-all.sql` 为唯一初始化来源，不要用业务服务启动代替迁移。生成 model 前按[后端规范](../go-zero-admin/AGENTS.md)准备新开发库，禁止用生成操作重置现有业务库。

### 数据库版本化迁移

- 完整初始化脚本在创建业务表前写入 `version=9, dirty=true`，全部表和种子导入成功后才清除 dirty。首次导入中断时先查 MySQL 导入错误，排除原因后在确认可重建的开发库重新完整导入。
- 已有库先备份，再使用 `data/db/migrations/` 和一次性 Docker `migrate` 服务升级。000008 增加角色编码保留名称约束，先按[迁移说明](../go-zero-admin/data/db/migrations/README.md#升级-000008-前检查角色编码)核对存量。000009 增加用户操作数据范围，已有角色默认沿用原有授权。
- `status` 输出 `current_version` 和 `dirty`。已有 version=2 可执行 `up`；**没有版本表的旧库不要直接执行 `up`**，必须先核对基线结构，避免错误迁移留下 dirty。失败时先修复原因，不用 `force` 掩盖结构差异。
- 已有租户按[租户数据库升级步骤](../go-zero-admin/data/db/migrations/README.md#升级已有租户库)单独备份并迁移。平台及租户的 `/ready` 要求版本记录唯一、等于当前镜像要求且 `dirty=false`。

```powershell
# 在后端目录执行；详细参数见 data/db/migrations/README.md
docker compose --profile migrate run --rm migrate status
docker compose --profile migrate run --rm migrate preflight
docker compose --profile migrate run --rm migrate up
```

### 数据库备份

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

### 基础后台演示

从仓库根目录运行 `docker compose up -d --build --wait`。首次启动会在空卷中导入初始化 SQL，包括 Web、API、admin-rpc、file-rpc、MySQL、Redis 和 RustFS。

保留已有演示卷升级时，先停止演示应用并备份，在仓库根目录运行 `docker compose --profile migrate build migrate`，然后依次执行[数据库版本化迁移](#数据库版本化迁移)中的 `status`、`preflight` 和 `up`。这些命令在根目录使用快速开始项目的 MySQL。确认版本后重新构建并启动演示。

打开 <http://127.0.0.1:18080/ready>，确认 `code=200` 且 `result.ready=true`，再按[快速开始](../README.md#快速开始)登录。端口冲突时设置 `GOZERO_DEMO_PORT` 或 `GOZERO_DEMO_STORAGE_PORT` 后重新启动。`docker compose stop` 保留数据卷。

### 完整平台开发栈

准备 Docker Compose 2.24+、Go 1.27.3、Node.js 24 和 pnpm 11.28.5。后端目录先准备 `.env.local`，在同一 PowerShell 终端设置：

```powershell
$composeArgs = @('--env-file', '.env.local', '-f', 'docker-compose.yml')
# AI 本地开发且已创建验证码覆盖文件时追加：
# $composeArgs += @('-f', 'docker-compose.ai-dev.local.yaml')
```

恢复已有栈：

```powershell
docker compose @composeArgs up -d --no-recreate --no-build --pull never --wait
```

- **宿主调试与容器栈不要同时跑**：宿主 `go run` 调试期间保持容器 `api`、5 个 RPC 与 `nginx` 停止（`docker compose @composeArgs stop api admin-rpc app-rpc file-rpc ai-rpc tenant-rpc nginx`），手动停止在 Docker Desktop 重启后依然保持；`api` 与宿主 API 都占用 `127.0.0.1:7001`，容器 RPC 与宿主 RPC 共用同一套 MySQL/Redis 和策略缓存，混跑会让权限来源不可预测，`api` 停着时 `nginx` 解析不到上游 `platform-api` 会循环重启。恢复容器栈前先停掉宿主服务。源码领先镜像时必须先执行 `build-images.ps1`，否则容器会悄悄运行旧代码。
- 12 个服务（nginx、api、admin-rpc、app-rpc、file-rpc、ai-rpc、tenant-rpc、mysql、redis、rustfs、qdrant、swagger-ui）已配置 `restart: unless-stopped`：Docker Desktop 重启后自动恢复，手动 `stop` 的容器保持停止（跨重启保留）。一次性 `migrate` 服务不加策略。不带 `--no-recreate` 的 `up -d` 会重建这些容器（策略随之生效），MySQL/Redis/RustFS 有短暂中断，数据卷不受影响；带 `--no-recreate` 时不重建，需要立即生效可用 `docker update --restart unless-stopped <容器名>`。

后端源码已更新或首次构建：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File ./data/scripts/build-images.ps1
if ($LASTEXITCODE -ne 0) { throw "后端编译失败" }
docker compose @composeArgs up -d --build --wait
if ($LASTEXITCODE -ne 0) { throw "Compose 启动失败" }
```

前端从 `go-zero-admin-react/` 启动：

```powershell
pnpm install --frozen-lockfile  # 已安装且声明未变时可省略
pnpm dev
```

### 就绪检查

```powershell
$ready = Invoke-RestMethod -Uri 'http://127.0.0.1:7001/ready' -TimeoutSec 15 -ErrorAction Stop
if ($ready.code -ne 200 -or -not $ready.result.ready) { throw "平台 API 尚未就绪" }
```

再打开 <http://127.0.0.1:5999/login>，使用正常凭据登录并检查获授权页面。AI 本地模式下 `/v1/sys/auth/captcha` 应返回 `enabled=false`。核对实际配置挂载和二进制版本，不能仅凭容器启动判断最新代码已验收。

### 宿主单服务调试

从后端目录先启动依赖，再按目标服务配置启动 RPC/API：

```powershell
docker compose --env-file .env.local up -d mysql redis rustfs
go run ./application/admin/rpc -f application/admin/rpc/etc/admin.yaml
```

宿主 API 默认连接宿主 `6001/6003`。确保 admin-rpc 能加载策略、文件操作能访问 file-rpc，端口不要与现有 Compose 冲突。

宿主 API 占用 `7001` 期间，容器 `api` 需保持停止，否则两者争用同一端口；容器 RPC 同样保持停止，避免与宿主 RPC 共用 MySQL/Redis 策略缓存；`nginx` 也一并停止，`api` 不在时它解析不到上游 `platform-api`，会反复重启。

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

- 宿主配置（`application/*/etc/*.yaml`）只绑定 `127.0.0.1` 并开启 pprof；容器配置（`docker/etc/*.yaml`）监听容器网络、关闭 pprof，compose 不发布这些端口。
- `/metrics` 是 Prometheus 文本格式；`/healthz` 返回 `OK`；`/debug/pprof/` 仅宿主配置可用，例如 `go tool pprof http://127.0.0.1:6062/debug/pprof/heap`。
- 各服务端口不同，宿主同时运行多个服务不会互相冲突。
- 未写 `DevServer` 段时该端点不启动：go-zero 对未出现的 optional 结构体不填默认值，必须显式配置。
- 启用后 go-zero 的请求指标开始采集（`http_server_requests_*`、`rpc_server_requests_*`），按路由、方法、状态码惰性创建，没有请求经过的服务暂时看不到这些指标。

### 指标采集与看板（可选）

`docker-compose.observability.yml` 是独立 compose 项目，提供 Prometheus、Alertmanager 与 Grafana，不随平台栈启动；不拉取或停止它们都不影响项目服务。所有 compose 命令都不需要额外环境变量。

```powershell
# 在后端目录；镜像固定为 prom/prometheus:v3.16.0、prom/alertmanager:v0.35.1、grafana/grafana:13.4.0
docker compose -f docker-compose.observability.yml up -d
```

- **Grafana 密码**：在 `docker/observability/grafana.local.env`（被 `*.local.env` 忽略）里只写 `GF_SECURITY_ADMIN_PASSWORD=<本地密码>`，不要把整个 `.env.local` 传给 Grafana。未设置时 Grafana 回退为默认 `admin/admin`。密码只在数据卷为空时生效，之后改环境变量不会改密码，需要在界面里改，或删除 `gozero-observability_grafana_data` 卷后重建。
- Prometheus 抓取平台栈容器网络内的服务名加 DevServer 端口（`api:6061`、`admin-rpc:6062` 等；`api` 服务的网络别名是 `platform-api`，采集用服务名 `api`），因此需要平台栈的服务容器在运行。
- **宿主 `go run` 模式下 6 个目标恒为 DOWN**（端口绑 `127.0.0.1`，容器抓不到），`ServiceDown` 会持续 firing。此时建议直接停掉观测栈，避免状态噪声和约 310 MB 内存占用。
- 访问 <http://127.0.0.1:9090>（Prometheus）、<http://127.0.0.1:9093>（Alertmanager）与 <http://127.0.0.1:3000>（Grafana，账号 `admin`）。
- 停止：`docker compose -f docker-compose.observability.yml stop`；连数据一起清掉用 `down -v`。
- 实测占用：Prometheus 约 32 MB、Grafana 约 260 MB、Alertmanager 约 14 MB，合计约 310 MB；内存上限 512 / 512 / 128 MB（`mem_limit`，超出即被 OOM 杀掉）。数据卷 `gozero-observability_prometheus_data`、`grafana_data`、`alertmanager_data`。
- 采集间隔 30 秒、保留 15 天；`api` 的指标按路由 × 方法 × 状态码展开，是 series 的主要来源。
- 观测栈复用平台栈默认网络 `gozero-platform_default`（`external: true`）；平台栈 `down` 后该网络被删除，观测栈 `up` 会失败。
- Prometheus 未启用 `--web.enable-lifecycle`（它会暴露无鉴权的 `/-/reload` 与 `/-/quit`），因此改采集配置或规则后需要 `up -d` 重建容器，热加载不可用。

#### 告警

- 规则在 `docker/observability/prometheus.rules.yml`，共 14 条；单元测试在 `prometheus.rules.test.yml`：

```powershell
$dir = (Resolve-Path 'docker/observability').Path
docker run --rm --entrypoint promtool -v "${dir}:/work:ro" -w /work prom/prometheus:v3.16.0 test rules prometheus.rules.test.yml
```

- 本项目业务错误统一返回 HTTP 200 + 业务码，RPC 侧统一为 gRPC `Unknown(2)`，因此**不能**用「HTTP 5xx」或「gRPC 非 0 状态码」判断业务失败。业务失败看 `gozero_admin_api_errors_total`（由 `pkg/xerr` 在统一错误出口按业务码与来源计数）。
- 熔断/丢弃数只在日志里（go-zero `core/load` 无 Prometheus 指标），无法用规则告警。
- **默认不发送通知**：`docker/observability/alertmanager/alertmanager.yml` 的接收端不含任何 notifier，告警只在 Alertmanager 界面与 API 可见。要接收通知，复制为同目录的 `alertmanager.local.yml`（被 `*.local.yaml` 忽略，不会提交），填好邮件或 webhook 接收端后 `up -d` 重建 alertmanager。

## 3. 日常开发与验证流程

先确认受影响页面、接口和直接调用方。跨端行为先更新[共享契约](api-contract.md)，再按[后端规范](../go-zero-admin/AGENTS.md)或[前端规范](../go-zero-admin-react/AGENTS.md)实现；开发中验证受影响行为，提交前执行该端完整自检。新增页面同时核对菜单可见性和服务端接口授权。

后端运行 `./data/scripts/verify.ps1`，前端执行 `pnpm exec tsc -b`、`pnpm lint`、`pnpm exec vite build`。AI 的 `GOZERO_AI_TEST_DSN` 和 `GOZERO_AI_TEST_REDIS` 只指向隔离实例，测试输出中的跳过项不得写成已通过。真实服务、浏览器桩和付费调用分别记录覆盖范围。

### 用量治理与持久结构维护

升级工作流或用量结构时，对照初始化 SQL 核对版本、账本、策略和授权，先在隔离库验证。历史未记账区间在结果中注明，配额与冲突以[共享契约](api-contract.md#用量与额度)为准。

### Qdrant 启动恢复与孤儿索引对账

摄取返回 503 或检索异常时，先核对 `Qdrant.Address`、集合、Embedding 配置和实际地址。配置有效时 ai-rpc 会退避重探测。自动对账必须先取得完整 ID 快照，失败或超限时不删除；集合丢失、模型或维度变更需评估影响范围后按授权重建。[实现与限制](../go-zero-admin/application/ai/rpc/internal/svc/kb_index_reconcile.go)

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
