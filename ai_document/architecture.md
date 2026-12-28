# 系统架构

## 服务与数据边界

[基础后台](../compose.yaml)仅运行 Web、API、admin-rpc、MySQL 和 Redis。[文件扩展](../compose.files.yaml)增加 file-rpc、RustFS 与一次性存储初始化任务。[AI 扩展](../compose.ai.yaml)仅增加 ai-rpc。两项扩展可独立启用或组合使用。迁移通过独立命令执行，不随服务启动。源码和发布包共用这些 Compose 配置，镜像来源由 [images.yaml](../go-zero-admin/docker/quickstart/images.yaml) 指定。

平台由一个 HTTP API 和 admin、app、file、ai、tenant 五个 RPC 服务组成。API 验证请求、建立身份上下文并调用 RPC。RPC 编排业务，由 model 访问 MySQL。服务使用配置中的 Endpoints 直连。建库以完整初始化 SQL 为来源，已有库按实际差异维护。[平台 Compose](../go-zero-admin/docker-compose.yml) · [数据初始化](dev-guide.md#数据初始化)

后台与 App 使用独立的 JWT、签发者和 Redis 会话空间。后台接口按身份、部门与操作授权；用户数据范围另在服务端查询和修改时校验。文件服务管理 RustFS 对象与业务引用，跨服务修改头像后按当前数据库值对账。响应、会话生命周期和引用失败语义见[共享契约](api-contract.md)。

## 部门授权

后台 API 校验会话后，通过一次 `GetAccessContext` 获取用户名、账号状态、本次有效部门和策略版本。admin-rpc 在同一条 SQL 中验证显式选择或读取当前主部门，仅在主部门失效时按排序和 ID 选取首个可用部门。旧版 API 仍可取得完整授权列表。API 的策略版本落后时先刷新，同版并发请求共用刷新结果。版本和 Casbin 实例作为同一快照发布。请求绑定与身份版本一致的快照，入口与后续权限检查共用该实例，版本不符时拒绝本次请求。[身份查询](../go-zero-admin/application/admin/rpc/internal/model/access_context.go)

Casbin 按用户、部门域、路由和 HTTP 方法作接口授权。部门域写作 `dept:<id>`，全局绑定使用 `*`。数据库保留业务角色编码，加载时映射为独立的角色标识。授权变更与策略版本在同一事务中提交。admin-rpc 从一致的数据库快照装载规则，API 获取 RPC 已验证的快照。两端收到 Redis 通知后刷新，并定期对账；仅在新版全部规则加载成功后替换当前实例。[鉴权模型](../go-zero-admin/pkg/casbinauth/enforcer.go) · [RPC 快照](../go-zero-admin/application/admin/rpc/internal/svc/service_context.go) · [API 策略加载](../go-zero-admin/application/admin/api/internal/svc/service_context.go)

请求可通过 `X-Dept-Id` 选择当前用户有权使用的部门。后台用户查询、写入和导出各自合并获得相应操作授权的角色范围。角色可配置 `ALL`、`DEPT_AND_CHILDREN`、`DEPT`、`SELF`，也可按动作继承基础范围；下级部门通过物化路径计算。菜单可见、接口授权和行级访问分别检查。租户隔离由各自的服务栈及数据库承担。[用户数据范围](../go-zero-admin/application/admin/rpc/internal/model/sys_user_model.go)

用户列表逐请求检查权限并查询当前页。仅当数据范围为 `ALL` 且未指定筛选条件时，同一 Model 实例内等待统计的请求可共用一次 [COUNT 查询](../go-zero-admin/application/admin/rpc/internal/model/page_total.go)。统计开始后到达的请求进入下一批，不缓存已完成的结果。列表与计数仍是两条独立查询，并发写入时可能看到不同快照。

## 后台任务与运维

导出、上传清理、租户创建核对共用[进程内工作池](../go-zero-admin/pkg/worker)。各服务限制并发，退出时取消并等待任务。数据库保存可恢复状态，唤醒信号只用于缩短轮询等待。新建导出任务立即唤醒本机工作池，空闲轮询从 15 秒逐步延长到 1 分钟。导出可重新领取。审计、导出和通知可分别设置[保留期](dev-guide.md#审计导出和通知保留期)，默认不删除历史。

普通操作审计由 API 异步投递，事务外安全事件由 admin-rpc 独立排队。两者共用[有界队列](../go-zero-admin/pkg/worker/audit_queue.go)实现，各自最多缓存 512 条，关停时预留 3 秒排空。同一 admin-rpc 实例按入队顺序核对历史登录和记录安全事件，避免把当前登录计入历史。发生时间在入队前确定。

启用指标采集后，分别观察 `gozero_admin_api_audit_pending`、`gozero_admin_api_audit_events_total` 和 `gozero_admin_rpc_security_audit_pending`、`gozero_admin_rpc_security_audit_events_total`。重点关注 `full`、`failed`、`panic` 和 `shutdown`。缓存失效失败按删除、安排重试和重试耗尽计入 `gozero_admin_cache_invalidation_failures_total`。身份、审核与头像归属判断直接核对数据库。

## 平台与租户部署

平台业务库保存 `tenant_registry`。只有平台栈运行可操作 Docker socket 和 Nginx 配置的 tenant-rpc；租户后台操作限定平台超级管理员。每个租户独立运行 API、admin/app/file/ai 四个 RPC、MySQL 和 Redis，使用专属持久卷。RustFS 为平台共享，租户使用各自的公开桶与私有桶。[平台 Compose](../go-zero-admin/docker-compose.yml) · [租户模板](../go-zero-admin/docker/tenant-stack/docker-compose.tenant.yml)

| 网络 | 服务与用途 |
|---|---|
| 平台默认网络 | Nginx 按专属别名 `platform-api` 访问平台 API，平台服务通过内网连接数据库与 RPC。开发 Compose 发布 Nginx 的 80 端口，API、MySQL、Redis 与 RustFS 的调试端口绑定宿主回环地址。 |
| 租户默认网络 | 租户应用、数据库和 Redis 内部通信。admin-rpc、file-rpc 有租户专属别名，租户模板没有发布宿主端口。 |
| 共享边缘网络 | 平台 Nginx、RustFS 和租户的 API、file-rpc 接入。Nginx 通过 `<slug>-api` 转发租户子域名，file-rpc 经此网络访问对象存储。平台 Nginx 同时接入平台默认网络。 |

创建时先核对租户标识、资源冲突和本机镜像，写入 `creating` 登记及专属运行配置。控制面先以 `--no-build --pull never` 启动 MySQL/Redis，初始化数据库和管理员，创建桶后置 `admin_account_ready`。随后以同一镜像策略启动全栈，等待租户 API 的 `/ready`，校验并重载 Nginx 路由后才置 `active`。失败保留阶段与安全错误信息。[创建实现](../go-zero-admin/application/tenant/rpc/internal/logic/tenantservice/create_tenant_logic.go)

启停、重置管理员与删除操作都按原 `instance_id` 核对登记，避免 slug 复用后误操作新租户。启用要求管理员已初始化，停用撤除路由并停止容器。重置密码后失效旧会话和缓存。删除另须确认 slug，清理专属资源后软删除登记。创建中断时只核对已初始化实例的就绪状态和路由，未确认阶段留待人工核查。[恢复检查](../go-zero-admin/application/tenant/rpc/internal/logic/tenantservice/reconcile_creation.go) · [删除](../go-zero-admin/application/tenant/rpc/internal/logic/tenantservice/delete_tenant_logic.go)

同名租户的创建、恢复和管理操作在 Redis 租约之外使用[状态卷文件锁](../go-zero-admin/application/tenant/rpc/internal/logic/tenantservice/start_tenant_logic.go)，持锁后复核实例标识。管理同一组租户的控制面必须共用支持文件锁的 `Tenant.StateDir`（平台默认挂载 `tenant_state`）。保留其中的 `.lifecycle-*.lock` 空文件，进程关闭句柄时自动解锁。运行配置或存储桶归属不符时停止相应操作。

## AI 应用

平台通过 [AI RPC](../go-zero-admin/application/ai/rpc) 的两个 HTTP 适配器接入 Dify 和 RAGFlow。外部平台负责文档、索引、模型和工作流。静态连接由运维注入，后台只读。动态连接支持公网 HTTPS 和运维预设的 API 地址。未预设的地址在保存前和实际拨号时校验公网 IP，使用独立连接池直连，不跟随重定向。ai-rpc 使用独立主密钥加密保存凭据，按连接 ID 和版本复用客户端。测试连接、发现资源和同步参数只读上游元数据，日常调用使用已保存的参数定义。[配置步骤](dev-guide.md#ai-与邮件)说明了版本选择与密钥轮换。

平台和各租户使用独立数据库、主密钥和稳定实例标识。新建租户使用登记时的实例标识，已有租户由运维单独设置。Dify 和 RAGFlow 旧协议建会话时使用按实例、用户、部门和应用派生的身份，旧会话沿用创建时的身份。RAGFlow v1 通过助手和会话标识续聊，由本地校验会话归属，不推定上游已按用户隔离。应用授权控制整个上游资源的访问，文档级权限仍由上游负责。需要不同可见范围时使用独立应用、数据集或凭据。

后台按部门和接口鉴权，AI RPC 复核角色与应用授权。MySQL 存储应用、角色映射、个人会话和调用记录。每次请求先以唯一标识登记，事务提交后访问上游，结束时写入状态、回答、来源及已知用量。未收到完整终帧时不重放。调用记录只展示元数据。[接口契约](api-contract.md#ai-应用)
