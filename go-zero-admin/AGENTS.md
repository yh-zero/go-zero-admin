# 后端开发规范

开发前先查[根规范](../AGENTS.md)与 [go-zero 官方指令](../.ai-context/go-zero/00-instructions.md)。框架用法按需查[官方知识库](../.ai-context/zero-skills/SKILL.md)，HTTP 行为以[共享契约](../ai_document/api-contract.md)为准。

## 1. 项目边界

一个 Go 模块承载 admin API 及 admin、app、file、ai、tenant 五个 RPC。业务实现放在 `application/`，共用基础设施或多服务复用的代码放在 `pkg/`，其中不导入服务 `internal` 包。现有业务目录还有 `data/`、`docker/`、`test/`。新增模块、架构层、顶层目录或依赖，以及超出任务的部署、数据或权限变更，按根规范确认授权。技术栈与部署边界见[架构说明](../ai_document/architecture.md)。

## 2. 生成入口与文件边界

从本目录运行[生成脚本](data/scripts/gen.ps1)，使用官方默认模板和项目参数。脚本先核对所需工具版本，API 和 Swagger 生成前执行 `goctl api validate --api application/admin/api/desc/admin.api`。生成后核对差异、签名、导入和注册。

| 来源与命令 | 生成后核对 |
|---|---|
| 改 `application/admin/api/desc/` 下的定义，运行 `./data/scripts/gen.ps1 api` | 核对路由、类型、逻辑分组和旧引用。`-RefreshHandlers` 仅刷新纯模板入口。CSV、下载、流式等手写 handler 在临时副本生成，对比后手工合入签名变化。 |
| 改模块 `rpc/desc/<模块>.proto`，运行 `./data/scripts/gen.ps1 rpc admin`（替换模块名） | 使用独立 proto package，如 `adminpb`。脚本按 proto 文件名命名并核对 gRPC 服务注册。已有 main 可能被 goctl 跳过，须核对实际入口。模块配置保留 `etc/<模块>.yaml`。 |
| 将[完整初始化 SQL](data/db/init/mysql-all.sql) 导入隔离的新开发库，运行 `./data/scripts/gen.ps1 model admin sys_user`（替换模块与表） | 通过环境变量 `MODEL_DSN` 指向该库，库名须为 `gozero_admin`，连接串不带查询参数。核对列、索引和缓存键，运行 `./data/scripts/gen.ps1 check-models` 比对全部模型。禁止重置业务库。 |
| 运行 `./data/scripts/gen.ps1 swagger` | 从同一组 `.api` 更新 `data/api/generated/`。 |

严格生成物包括 `*_model_gen.go`、protobuf 文件、RPC `client/<service>/*.go` 和 `internal/server/<service>/*_server.go`、`routes.go`、`types.go` 及 Swagger 描述。改来源后重新生成。logic、config、svc、main 是可扩展骨架；handler 保留协议处理。中间件、model 扩展和测试按职责手写。引用类型与方法先核对实际签名。手写命名沿用项目的 `XxxRpc`、`Id`、`Url`、`Ip` 风格。

## 3. 请求、数据与响应

- handler/server 处理协议，logic 编排业务，ServiceContext 注入依赖，逐层传递 context。API logic 转换参数并调用 RPC，RPC 按可信身份独立校验权限和业务条件，不交付空实现。
- 在 `.api` 的 `validate` 标签按列宽、枚举、RPC 和契约声明约束，可选字段以 `omitempty` 开头。logic 调用 `svcCtx.Validator.StructCtx`，失败返回 `xerr.REQUEST_PARAM_ERROR`。
- SQL、分页、关联写入和软删除放在 model 扩展，logic 指定数据范围。按更新、软删和缓存语义选生成方法或参数化查询。多列用带 `db` 标签的结构体，单列可用标量，Unix 时间在 SQL 中显式转换并命名。
- 列表只读必要列，关联与统计用集合查询防止 N+1。大集合限量分批，长遍历优先用稳定排序和唯一键续查。完整性判断用存在性查询或查到命中、耗尽，不能只看首页。高频查询核对索引、执行计划与 SQL 次数。
- 原子写入共用 `TransactCtx` 和 `sqlx.Session`。依赖现状时加锁或条件更新，核对影响行数，区分幂等、冲突与未找到。并发编辑校验版本或原始值。提交后再发策略通知、失效 ID 及新旧唯一索引缓存，区分提交失败与缓存失败并安排补偿。
- 异步任务限制并发、队列和执行时间，明确领取、成功、失败、超时恢复条件。区分外部操作的尝试、确认成功和结果未知，迟到回执不得推进新一轮任务。
- 业务错误使用 `pkg/xerr`。普通 JSON 端点沿用 `httpx.SetOkHandler` 和 `SetErrorHandlerCtx`，保留审计与统一信封。SSE、下载等由 handler 按契约输出；参数解析、校验及建立 RPC 流失败走统一错误出口；响应提交后走协议错误流程，写入或 Flush 失败立即结束连接。保持身份、权限和审计链。

## 4. 配置

在 `internal/config` 定义字段。对含环境占位符的 YAML 用 `conf.UseEnv()` 加载，同时核对主入口、二次加载、宿主与容器配置；租户涉及同一能力时还须核对生成模板。直接 `go run` 前在启动终端显式设置进程环境；框架不会自动读取 `.env.local`。Compose 的 `--env-file` 负责编排插值，服务用 `env_file` 或 `environment` 接收进程变量。租户使用专属配置和凭据，核对已有快照与新建模板各自的生效范围。实际构建、启动和就绪检查见[开发手册](../ai_document/dev-guide.md#2-构建启动与就绪检查)。

## 5. AI、工作流与知识库

- 外部模型统一经 `pkg/llm` 封装和用量治理。聊天发送编排限制最多五轮工具调用；每次真实供应商尝试记独立账本，消息/步骤保存该结果的已知用量，未取得的部分保留未知。密钥、提示词和原文遵循[共享契约](../ai_document/api-contract.md)的日志与响应边界。
- 工具实现 `pkg/agenttools.Tool`，准确描述用途和参数，执行前验证长度、格式及业务约束。无状态工具可在 `init` 注册；需依赖的工具在 svc 装配时 `RegisterIfAbsent`。归属从可信上下文 `WithActor` 传递。模型输出及工具参数按不可信输入处理，禁止直接拼接 SQL、命令、文件路径或 HTML。
- 会话、流程、任务和知识库按操作者隔离。审批在指定步骤执行前暂停，包含最后一步；执行快照、断点和原子领取共同防止迟到请求重复执行。DSL、降级、取消和结果未知的行为以共享契约为准。
- MySQL 提交资料与分块后才执行 Embedding 和 Qdrant upsert，随后确认分块就绪。向量操作经 `pkg/vectordb.Store`，删除对不存在的 ID 幂等。检索按 owner/kb 过滤后回 MySQL 复核归属、就绪及软删状态；Redis 缓存与 Qdrant 索引均为派生数据。
- 集合名含 Embedding 模型和维度，更换时使用新集合并核对重建范围。Qdrant 服务端与 go-client minor 版本配对，升级按根规范授权并先做数据卷快照。

## 6. 验证

按[根规范](../AGENTS.md#9-任务完成定义)分阶段验证。改动的 Go 文件用 `gofmt` 格式化，核对导入、依赖和生成差异，编译并测试受影响包。未授权修改依赖时按[自检脚本](data/scripts/verify.ps1)在临时副本执行 `go mod tidy -diff`。CI 执行全量构建和 `go test ./...`。

| 涉及行为 | 必验边界 |
|---|---|
| 会话 | 有效签发、无效拒绝、撤销后访问和刷新均失效、拒绝旧令牌重放，同一刷新令牌并发最多成功一次 |
| 写入与授权 | 省略与清空、并发冲突、回滚、删除后读写和缓存一致性。启停等间接改变授权的操作也要核验委派范围 |
| 查询与任务 | 整批、跨批、排序值相同，重复或迟到请求、状态竞争、失败恢复与防重复执行 |
| 表结构、必要种子 | 同步初始化 SQL、手写迁移与 [RequiredVersion](pkg/dbschema/ready.go)。[已有库升级](../ai_document/dev-guide.md#数据库版本化迁移)在取得迁移锁后复核版本和 dirty。验证新库、旧数据保留、异常或 dirty 拒绝就绪，涉及租户库时单独验证 |
| 流式响应与协议中间件 | 注册路由、选项范围、中间件链、即时输出、写入和 Flush 错误传播、取消释放及开流前后失败 |
| 模型、Embedding 与额度 | 授权、降级、防重复调用、按尝试记账和未知用量 |

依赖隔离库的测试使用[专项入口](../.github/scripts/test-migrations.mjs)，新增相关包同步登记并核对实际执行，禁止使用平台地址兜底。其他外部依赖按[开发手册](../ai_document/dev-guide.md#3-日常开发与验证流程)隔离验证。
