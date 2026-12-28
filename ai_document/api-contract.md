# API 契约（前后端共同遵守）

本文规定后台与 App 的对外行为。改动先更新契约，再同步两端。🚧 表示约定或真实联调尚未完成，✅ 表示对应范围已联调。

## 响应与认证

### 响应格式

业务成功与常规业务错误使用 HTTP 200 信封：`{ "code": 200, "msg": "操作成功", "result": {} }`。HTTP 200 不等于业务成功；`/ready` 未就绪返回 HTTP 503。错误响应可不包含 `result`。成功由 `httpx.SetOkHandler` 包装，错误走 xerr，不另造信封。

API 识别到 RPC 熔断或自适应降载时返回 HTTP 503、业务码 503。框架在 HTTP 入口直接拒绝的请求可能只有 HTTP 503。客户端保留会话，写请求先核对结果，不自动重放。普通业务拒绝仍按原业务码处理。

### 验证码与登录

验证码和登录公开，刷新须提供刷新令牌，其他认证接口须有有效会话。

- `GET /v1/sys/auth/captcha` 返回 `enabled/captcha_id/image_base64/expires_at`。启用时 ID 为 64 位 hex、图片为 PNG data URI、时间为 Unix 秒；关闭时分别为空串、空串、0。前端仅在明确收到 `enabled:false` 时隐藏验证码，配置失败暂停登录。
- `POST /v1/sys/auth/login` 返回 `access_token/expires_at/refresh_token/refresh_expires_at/session_id`。`POST /v1/sys/auth/refresh` 一次性轮换刷新令牌，并发使用同一令牌至多成功一次。刷新时账号不存在返回 401，查询账号遇到数据库错误返回 505，客户端保留当前会话。
- 连续 5 次密码失败临时锁定 15 分钟，只影响新登录；到期重新计数，管理员可提前解锁，业务码 10008。
- 登录、退出、撤销会话和账号变更等事务外安全事件在结果确定后由 admin-rpc 单独排队，按事件发生时间写入 `sys_audit_log` 的 `module=security`。异常登录先核对历史再记录本次登录，安全事件和提醒可能稍后可见。不保存密码、令牌或完整请求体。
- 异常登录：已有成功登录后，本次 IP 和设备均不在最近 30 天记录中时生成 `abnormal_login`；全局工作区和安全中心提示最近 7 天数量。用户可关闭当前提醒，新异常重新提醒。

### 会话与权限

- 请求头：`Authorization: Bearer <access_token>`；多部门用户可传 `X-Dept-Id`，但必须是服务端允许的部门。权限码格式为 `sys:<模块>:<动作>`，前端隐藏不能替代服务端鉴权。
- 服务端根据当前账号、有效部门授权和策略版本确定操作部门。JWT 的 `dept_id` 仅记录签发时的主部门。显式选择无效部门返回 403，未选择时沿用主部门及原回退规则。
- `GET /v1/sys/dept/my` 默认返回完整可选部门列表。切换器可传 `compact=true`，此时 `result.list` 每项仅含 `id` 和 `name`，可见范围和顺序不变。
- 退出、撤销、改密或启停状态实际变化后，旧访问令牌和刷新令牌失效；重新启用不恢复旧令牌。刷新返回的 `expires_at` 不晚于会话绝对到期时间。
- `POST /v1/sys/auth/logout` 接收 `all_devices`；`GET /v1/sys/auth/sessions` 返回设备字段 `id/device_name/ip/user_agent/created_at/last_seen_at/expires_at/is_current`，`DELETE /v1/sys/auth/sessions/:id` 仅撤销本人会话。
- `GET /v1/sys/auth/security-events` 接收 `page/page_size/action`，仅返回本人事件：`id/action/result/ip/user_agent/detail/created_at`，`abnormal_count` 为最近 7 天异常数。
- 登录签发、改密和启停使用同一用户行锁；App 审核状态变化同样使旧会话失效。浏览器刷新使用 Web Locks，旧标签页不得清除另一标签页的新会话。

## 通用结构

| 项 | 约定 |
|---|---|
| JSON 字段 | snake_case |
| 时间 | int64 Unix 秒；步骤内部时间戳可用毫秒 |
| ID | 业务实体为 int64；会话等字符串标识按接口定义 |
| 分页 | `page/page_size`，默认 1/20，最大 100；响应 `list/total` |
| 部分更新 | 省略/null 保持，显式空值只清空允许字段；数组空集是否清空按接口定义 |

### 账号与密码

- 用户名创建时 2–64 字符；登录和筛选上限 64。
- ✅ 设置类密码至少 8 个 Unicode 字符、最多 72 字节，必须同时包含字母和数字；自助改密不得复用当前密码。强度不足返回业务码 10009。App 注册保留 8–64 字符且不超过 72 字节。
- 用户/部门 `status` 仅 1/2；`dept_id:0` 表示未分配，`avatar_file_id:0` 表示解绑。

### 错误码

| code | 含义 |
|---|---|
| 200 | 成功 |
| 400 | 参数或业务校验失败 |
| 401 | 登录过期或未登录 |
| 402/403/404/409/429 | 令牌失败/无权限/不存在/版本或幂等冲突/用量或限流拒绝 |
| 499/504 | 请求取消/请求超时，写操作结果可能未知，先查询现状 |
| 500/503/505/506 | 内部错误/服务不可用/数据库失败/更新未生效 |
| 10001-10009 | 用户与认证业务码；10008 临时锁定，10009 密码强度不足 |
| 20001-20007 | 角色、菜单、部门、字典、API 业务码 |

## 模块路由

### 可选设备示例

仅在[设备示例](module-example.md)生成的开发副本中注册，默认平台不开放这些路由。前缀为 `/v1/sys/device`。设备字段为 `id、asset_code、name、dept_id、owner_id、version`，归属人和部门取自可信会话，资产编号创建后不可改，软删除后保留编号。

- `GET /list` 接受可选 `page、page_size、keyword`，返回 `list、total`。`GET /:id` 返回 `device`，详情与列表使用相同数据范围。
- `POST /create` 接收 `asset_code、name`。`PUT /:id` 接收 `name、version`。`DELETE /:id/:version` 按原版本删除。写入成功返回空结果。缺权限返回业务码 403，不存在或超出数据范围返回 404，重复编号或版本冲突返回 409。
- `POST /export` 接受可选 `keyword`，按相同数据范围导出 UTF-8 CSV，超过 1000 条时拒绝并提示缩小筛选范围。创建、更新、删除、导出的按钮权限分别为 `sys:device:create`、`sys:device:update`、`sys:device:delete`、`sys:device:export`。

### 默认路由

完整 HTTP 签名从 [admin.api](../go-zero-admin/application/admin/api/desc/admin.api) 按模块查阅。下文 HTTP 短路径接在对应模块前缀后，健康检查 `/ping`、`/ready` 直接从根路径访问。

- [后台模块](../go-zero-admin/application/admin/api/desc/sys)共用 `/v1/sys`，后接认证 `/auth`、用户 `/user`、角色 `/role`、菜单 `/menu`、部门 `/dept`、字典 `/dict`、文件 `/file`、审计 `/audit`、个人资料 `/profile`、API 资源 `/api` 或租户 `/tenant`。
- [通知](../go-zero-admin/application/admin/api/desc/sys/notification.api)用 `/v1/sys/notification`，[异步导出](../go-zero-admin/application/admin/api/desc/sys/export.api)用 `/v1/sys/export`。
- [App 独立认证域](../go-zero-admin/application/admin/api/desc/app/app.api)用 `/v1/app`，[后台 App 管理](../go-zero-admin/application/admin/api/desc/sys/app.api)用 `/v1/sys/app`。
- [AI 应用](../go-zero-admin/application/admin/api/desc/sys/ai.api)统一使用 `/v1/sys/ai`，基础演示版不装配 AI RPC。未装配时，个人菜单和权限码接口隐藏 AI 入口与按钮，直接调用返回服务不可用。

## 后台管理行为

### 健康与审计

- 普通操作审计和事务外安全事件使用独立的有界内存队列。审计慢、队列满或投递失败不改变业务结果。队列满、写入失败、停机未排空或进程异常退出可能丢失记录，按投递指标监控。业务事务内的校验、登录失败计数、锁定和会话撤销仍同步完成。请求截止时间已过或连接中断时，返回结果可能未知，先核对业务状态。

- `/ping` 返回存活。`/ready` 检查必要 RPC、MySQL 和 Redis，并要求数据库迁移版本唯一、与当前服务匹配且 `dirty=false`。数据库版本 3 还要求 `ai_connection` 表存在，未启用 AI 也使用同一数据库结构。未就绪时返回 HTTP 503。已有租户启用前也检查其独立数据库，通过后才恢复路由。
- 审计记录操作者、路径、结果和耗时，不记录密码、令牌或完整请求体。普通写请求的 `created_at` 为请求结束时的 Unix 秒，排队不改变事件时间。列表的 `dept_id` 来自本次请求实际使用的后台部门，0 表示无部门，历史记录或缺少可信部门信息时为空。
- 列表支持 username/method/path/ip、时间及耗时筛选。`POST /v1/sys/audit/export` 复用筛选导出 UTF-8 CSV（含 BOM），单批最多 10000 行，做公式注入转义。同步及新生成的异步审计 CSV 均在末尾追加 `dept_id`，未记录时留空，已生成文件保持原样。`Audit.RetentionDays=0` 不自动删除，正值按事件时间保留，必须覆盖异常登录回溯期和最近 7 天的提醒窗口。

### 用户、角色与数据范围

- ✅ `GET /v1/sys/user/:id/permissions` 仅超级管理员。返回目标用户角色、授权来源、接口判定和数据范围；`dept_id` 省略使用默认部门，越界 403，停用用户无有效权限。
- ✅ `POST /v1/sys/user/import` 同时要求导入和新增用户权限。CSV 为 UTF-8（可带 BOM），表头 `username,dept_id,real_name`，最多 64 KiB/100 行；先预检，再用相同 CSV、`confirm=true` 和 `row_numbers` 确认。部门必须有效且在操作者范围内，重复账号不覆盖，新账号默认停用。
- ✅ `GET /v1/sys/dept/directory` 使用独立菜单和接口授权，只返回当前部门启用且未删除的直属成员，支持搜索和负责人标记；无有效部门返回 403。
- 用户查询、写入和用户导出分别使用角色的 `read_data_scope/write_data_scope/export_data_scope`。各字段接受 `INHERIT/ALL/DEPT_AND_CHILDREN/DEPT/SELF`，新增和存量默认 INHERIT，继承该角色的 `data_scope`。更新省略保留原值，显式 INHERIT 恢复继承。每次仅合并当前部门域下授予相应接口操作的有效角色范围。用户权限说明中的可见人数按用户列表查询计算。越界目标返回 403，`dept_id=0` 不代表全部部门，`SELF` 不能创建他人。个人资料和认证状态固定本人；`GET /v1/sys/menu/my`、`GET /v1/sys/menu/my/perm-codes` 与本人通知接口只依赖有效会话，不要求菜单管理权限。
- 角色 `code` 创建后不可修改；主部门实际变更和角色分配仅超级管理员执行，禁止移除最后一个有效超级管理员。角色菜单编辑必须携带 `expected_menu_ids`，不一致返回 409，整次回滚；`[]` 表示空集，比较忽略顺序和重复项。
- 修改角色基础、读取、写入或导出范围时，`PUT /v1/sys/role/:id` 在 `expected_scope_values` 对象中提交所改字段在详情中的原值，键名与更新字段一致。缺少实际变更字段的原值返回 400，原值过期返回 409，整次更新回滚。角色表单只发送改动的字段，各范围独立比较。普通资料编辑及旧客户端原样回传当前范围可省略该对象。
- 委派共享角色时，服务端校验目标绑定域中的操作权及对应动作的数据范围。全局绑定要求拥有全局域的对应操作权，无法确定覆盖关系的自定义策略由超级管理员维护。仍绑定 AI 应用的停用角色仅允许全局超级管理员重新启用。
- 管理员重置密码时，目标在其用户写入范围内且启用；只有全局超级管理员可重置全局超级管理员的密码。本人通过个人改密入口核验原密码。
- 创建角色时授予初始菜单、通过通用角色编辑写入菜单集合（含清空），以及专用菜单分配，均要求在当前部门拥有分配菜单的操作权；仅编辑角色资料无需此权限。
- 用户详情返回 `role_bindings_version`，对应本次读取的角色及部门域绑定集合。用户列表仅返回概要，绑定版本从详情取得。更新用户携带 `role_ids`（含清空）或实际变更主部门时，须提交该次详情的 `expected_role_bindings_version`。缺失或格式无效返回 400，绑定已改变返回 409 并回滚整次编辑；普通资料编辑无需版本。冲突后重新加载详情方可重试。
- 角色详情可选 `include_menu_impact=true` 返回 `menu_impact`，需同时具备目标角色菜单授权管理能力。包含去重绑定人数、可见部门和各部门人数、隐藏部门数、全局域及未分配部门标志、绑定快照。普通管理员只见当前部门明细，超级管理员可见全部；停用但未删除的绑定用户计入影响。授权弹窗按打开时的菜单基线展示新增与撤销，并在保存时提交 `expected_impact_snapshot`。人员或绑定域变化返回 409，即使各部门人数相同也需重新核对。未请求预览的现有接口调用仍按原菜单集合校验。
- 业务角色编码不得使用保留主体或域标识。后台显示和返回业务编码，服务端为 Casbin 分离用户和角色标识；策略与版本在同一事务变更，两端按版本对账，非法快照整份拒绝。
- 创建、编辑、删除和菜单更新提交后按实际变化失效角色 ID/Code 缓存；已删除角色不可恢复。
- 用户删除或更新提交后，头像引用对账失败只记录服务端错误，不返回用户变更失败，后续沿用原操作重试。撤销会话失败仍按安全策略处理。
- 部门负责人使用 `leader_user_id`，0 表示未关联；正值必须是操作者范围内的启用账号，不自动授予角色。部门直属成员沿用用户列表权限，人数不可见时前端显示“—”，不解释为无人。存在子部门、归属用户或成员授权时禁止停用/删除。

### 菜单、字典与 API

- 菜单与字典的 PUT 仅提交改动字段。可选对象 `expected_values` 携带这些字段的原始值，包含该对象时必须逐字段对应，`api_ids` 按集合、`items` 按有序内容比较。空数组、空字符串、0、false 均为有效原值。事务锁内发现旧值变化时拒绝整次写入并返回业务码 409，重新读取后由用户确认。省略整个对象的旧客户端仍支持部分更新。

- `GET /v1/sys/menu/my` 同时返回 `list` 和 `perm_codes`，按钮码由同一批当前部门的有效菜单记录生成，过滤空值、重复项和已关闭的文件权限。空集合返回 `[]`。保留 `GET /v1/sys/menu/my/perm-codes` 用于兼容，服务端操作仍独立鉴权。
- `GET /v1/sys/dict/code/:code` 的 code 从路径绑定。角色、菜单、字典创建时 status 默认 1，仅允许 1/2；角色 data_scope 默认 SELF。
- 菜单创建、移动和子树删除在同一事务处理授权关系及软删除，已删除菜单不能恢复。`POST /v1/sys/api/sync` 按实际注册路由增量 upsert，返回 `added/updated/removed`，`removed` 固定 0。
- 菜单/按钮通过 `sys_permission(menu_id,api_id)` 显式关联 API；角色授权按映射重建，策略只使用 `sub/dom/obj/act`。无映射不隐式获得 API 权限。
- 菜单创建和更新接受 `api_ids`，管理树回显已绑定的 ID 集合。更新时省略该字段保留关联，显式空数组清除全部，非空数组替换集合。未知 API 拒绝整次写入。
- 实际修改 API 关联时，操作者须拥有所增减的接口操作权。菜单已被角色引用时，变更关联或启停带有效 API 关联的菜单，均须有权为每个受影响角色分配菜单，且变更前后的授权均在可委派范围内。涉及自己绑定的角色或内置超级管理员角色，由全局超级管理员维护。状态不变时，省略或原样保存关联不触发委派。
- 非超级管理员不能修改内置超级管理员角色或自己绑定的角色，也不能授予超出自身权限和数据范围的操作。
- ✅ 权限映射完整性检查读取实际注册路由和初始化 SQL：受保护路由必须存在 `sys_permission`，public、本人和仅超级管理员路由必须显式分类；缺失映射或未知 `api_id` 测试失败。

### 通知与任务中心

- `GET /v1/sys/notification/my` 返回本人可见通知、未读数，支持 unread_only 和分页。传 `unread_count_only=true` 时仅统计本人可见的未读通知，忽略分页及 unread_only 筛选，返回 `list=[]`、`total=unread_count`。独立菜单权限不影响本人通知。仅启用通知保留期后，才会分批清理超过保留期的已过期、已下线通知和已读记录。
- `POST /v1/sys/notification/my/read` 支持单条或全部已读，只操作当前会话用户，不依赖菜单权限。通知链接只允许以 `/` 开头的站内路径。
- 管理接口 `GET/POST /v1/sys/notification`、`POST /:id/offline` 需要 `sys:notification:manage`。通知级别为 info/success/warning/error，受众支持 ALL、USER、DEPT、ROLE；过期、下线、未发布记录不可见。
- 账号临时锁定、管理员强制下线、用户导入完成和导出任务完成/失败写入通知；通知失败不掩盖原业务结果。

### 异步导入导出中心

- 任务列表、详情和文件限创建者在创建时的部门身份访问。越出归属的详情和文件按不存在处理。下载用户文件时还须具备当前用户导出权限，且文件中的用户均在当前可导出范围内；范围收窄后可按新范围重新创建任务。

- 用户导入仍使用 `POST /v1/sys/user/import` 的预检与确认流程。用户管理和审计日志列表按当前筛选条件直接创建导出任务；导出接口提供 `POST /v1/sys/export/tasks`、`GET /tasks`、`GET /tasks/:id` 和 `GET /tasks/:id/download`，管理权限为 `sys:export:manage`。不再提供独立导出中心菜单，任务查看和下载位于通知中心的“导出任务”页签。
- 导出类型 users/audit，params 必须是 JSON 对象字符串；任务 pending/running/succeeded/failed，执行采用条件更新原子抢占，防止重复执行。用户导出沿用当前数据范围，审计导出沿用现有筛选，单批最多 10000 行，超过上限直接失败，不静默截断。完成/失败状态更新必须实际影响一行，状态已变化时不发送误导通知。
- 结果以 UTF-8 CSV（含 BOM）保存于任务表，上限 16,777,215 字节，超限明确失败。下载单独设置 30 秒 HTTP 预算。完成或失败通知创建人。启动和运行期间持续领取 pending 任务，running 超过 10 分钟可重新领取，仅当前领取者可写入终态。正常停机中断生成时按原领取凭据退回 pending，退回未确认时由超时接管机制恢复。

- `Export.RetentionDays=0` 默认长期保留。启用后，已成功或失败且完成时间早于保留期的任务从列表隐藏，详情和下载返回业务码 404。后台分批删除任务和 CSV 正文。待执行、运行中或完成时间缺失的任务保留。

### 文件与引用

- 基础版关闭文件服务，当前菜单和权限码隐藏文件入口、`sys:file:*` 与 `sys:app:user:avatar`。后台用户列表、详情和个人资料隐藏头像 ID、地址，库中绑定保留。修改其他资料时省略 `avatar_file_id`，不要回传 0。
- 关闭期间，已通过鉴权的有效文件请求和头像写入返回 HTTP 503、业务码 503。删除仍绑定头像的后台用户也会被拒绝（业务码 503），须先启用文件服务。切换模式后刷新页面重新获取权限。

- 上传前持久登记对象键，确认文件记录和完成登记在同一事务内提交。multipart 转发仅在完整读完文件且字节数与表单一致后提交，读写异常取消上传流。存储或提交结果未知时由后台核对数据库归属，清理未发布对象。首次确认删除成功后至少等待两分钟，复查成功才移除登记。清理失败、进程中断和迟到回执均不能替代复查。已生效的文件继续走原删除和引用规则。

- 文件列表支持名称、类型、扩展名、大小、时间和 `cleanup_pending_only` 筛选；详情及引用仅上传者可读，统计按当前上传者汇总。历史 `sha256` 可为空。
- `POST /v1/sys/file/upload` 接收 `name/content_base64/scene/visibility`，`POST /upload-multipart` 接收 file 及 scene/visibility。单文件最大 10 MiB；头像仅 JPEG/PNG/GIF，拒绝 HTML/SVG 和路径型名称，服务端推断 MIME。
- 私有文件链接、删除和引用新增验证上传者；公开文件链接允许已认证用户读取。头像引用按 `(file_id,ref_type,ref_id)` 幂等维护，删除文件同时检查计数和明细。
- 删除先锁文件并核对上传者和引用，软删后停止提供链接和新增引用；对象存储确认删除后记录 `object_cleaned_at`，未完成时可用原删除操作重试。
- 引用移除没有 HTTP 入口，仅由内部 RPC 按业务类型/ID 处理；`keep_file_id` 省略时精确移除 `FileID`，传入时必须为 0，表示全部释放。App 自查头像固定 `public_only`，后台为 App 设置头像只接受管理员本人上传的公开文件。

## App 认证与管理

### App 认证与个人资料

- App 公开端点仅 register/login/options/email-code；其余请求校验 App 会话和用户当前状态。后台与 App 使用不同 JWT、签发者及 Redis 命名空间，不能交叉访问。
- `POST /v1/app/auth/register` 接收 account/password/nickname/email_code，注册后为 pending，审核 active 后才可登录。`login/refresh` 返回 `access_token/expires_at/refresh_token/refresh_expires_at/session_id/user`，刷新原子轮换；`logout` 接收 `all_devices`。
- `POST /auth/email-code` 接收 account，SMTP 验证码默认 600 秒，成功后原子消费，输错不删除；缺 SMTP 配置明确返回不可用，不伪造发送成功。账号规范化后最长 128 字节。
- `GET /v1/app/profile` 返回 user；`PUT` 接收可选 nickname，省略/null 保持、空串清空。`GET /v1/app/membership` 返回当前用户有效会员 list，不接受 user_id 或 access_token 字段。

### 后台 App 管理、会员与反馈

- 后台 App 用户支持列表、详情、审核、头像和会话管理。`POST /users/:id/review` 接收 status/reason 及 `expected_status/expected_reason`，不一致返回 409；`PUT /users/:id/avatar` 接收 file_id（0 解绑）。会话列表最多 20 条，只含安全设备字段，撤销后旧会话失效。
- `PUT /users/:id` 仅允许 nickname/remark，省略/null 保持、空串清空，备注最多 500 字符，内部备注不出现在 App 侧。
- `POST /v1/sys/app/memberships` 接收 user_id/plan_code/benefits/request_id/duration_days（1..3650），request_id 必填且幂等；`DELETE /memberships/:id` 撤销。有效期为 starts_at <= 当前时间 < expires_at 且未撤销。
- `GET /v1/sys/app/membership-plans` 只返回启用 `app_membership_plan` 字典项，不新增套餐销售系统。
- App `POST /v1/app/feedback` 接收非空纯文本 content（≤2000 字符），初始 pending；本人只能读取自己的反馈。后台列表和回复使用可信 Actor 与 Casbin，回复最多 2000 字符，状态仅 pending/resolved。
- App 导航包含 APP用户、会员管理和意见反馈。菜单可见性与接口授权独立，新增操作默认仅关联超级管理员。

## 租户

- 租户路由仅平台超级管理员：`POST /v1/sys/tenant/create`、列表、详情、start/stop/delete/reset-admin。创建返回 tenant/admin_password，重置返回 new_password，仅当次展示，列表和详情不返回密钥。
- 创建、列表与详情的租户信息含 `instance_id`（UUID）。启用、停用、重置管理员和删除必须在 JSON 体携带操作对象原有的 `instance_id`，删除还须提供 `confirm_slug`。缺少或格式错误返回 400，实例已更换按不存在处理。刷新列表后重新确认操作，禁止用新实例标识自动重试旧请求。
- 创建进入 creating，管理员与桶就绪后可标记 `admin_account_ready`，应用就绪并装载路由后为 active；删除先持久化 deleting，再清理路由、容器和对象存储，全部完成后软删除，失败可重试。
- `slug=platform` 为保留标识，`localhost/platform.localhost` 保留给平台；平台别名 `platform-api` 与租户别名 `<slug>-api` 分开。详情抽屉只读。

## AI 应用

AI 工作台、应用管理、调用记录对应 `/ai/chat`、`/ai/apps`、`/ai/calls`。HTTP 使用后台身份和当前部门，服务端复核接口及应用授权。授权角色为空时仅超级管理员可用。应用配置与角色授权全局生效，新增、编辑、启停、授权、删除和连接测试要求全局超级管理员身份及相应接口权限。拥有列表权限的其他角色只读。普通用户只能读自己在当前部门创建且仍有权限的会话。非超级管理员的调用记录仅限当前部门，记录接口不返回问题、答案、引用正文、外部会话标识或凭据。

- `GET /workspace` 返回可用应用，`GET /threads`、`GET /threads/:id` 分页查历史和消息。应用换版或仅连接停用时，仍有权限的原会话只读。每条消息包含问题、回答、来源标题与摘录、状态和可空 tokens。时间为 Unix 秒。
- 历史和消息保留 `page`、`page_size` 分页，返回 `total`（当前筛选范围总数）和 `has_more`（还有更早的数据）。从最新一页开始，续查时省略 `page` 或设为 1，保持原筛选条件。会话按更新时间、ID 倒序，以末条的 `updated_at` 和 `id` 同时传 `before_updated_at`（Unix 秒，最大 253402271999）、`before_id`。消息按 ID 从新到旧取页、页内正序，以首条的 `id` 传 `before_id`。游标值为正整数，不包含边界记录。每次读取仍按当前权限和归属过滤。
- `POST /messages/stream` 接收 request_id（UUID）、app_id、可选 thread_id、question（1–16000 字）和可选 inputs（字符串键值）。服务端按保存的表单校验必填项、选项、数字和长度，拒绝未知字段及覆盖固定值。工作流的 query 取自 question。参数不另存入会话。服务端先登记请求再访问上游，重复请求号拒绝执行，同一会话仅允许一次在途请求。`GET /requests/:request_id` 只按原标识查结果，断流、超时或取消不得自动重发。
- `GET /apps` 返回配置和角色 ID，`GET /options` 返回可选角色和可用连接名称与平台。创建用 `POST /apps`，全量编辑与启停用 `PUT /apps/:id`，删除用 `DELETE /apps/:id?version=N`，替换角色用 `PUT /apps/:id/roles`（显式空数组撤销所有授权），连接检查用 `POST /apps/:id/test`。版本初始为 1，每次编辑或授权加一，修改带原 version，冲突返回 409。Dify 按连接选择应用，支持 chat/workflow。RAGFlow 需填 external_id，支持 chat/retrieval。
- 仅全局超级管理员及对应接口授权可管理和发现连接。`GET /connections` 返回 editable、allowed_bases、list，含只读配置（id=0）。动态连接需配置连接主密钥和实例标识。可以输入公网 HTTPS 地址或选择预设地址。HTTP 和非公网地址须精确匹配运维允许的 API 前缀（忽略末尾斜杠）。未预设的地址在测试、保存和实际建连时检查公网目标，不跟随重定向。
- `POST /connections` 提交 name、platform、base_url、protocol、api_key、enabled。正常创建要求非空名称。新增前测试复用该接口的管理权限，传 `test_only=true`、空字符串 name 和 `enabled=false`，只读取上游元数据验证连接和密钥，不保存、不调用模型。测试与创建成功均返回空结果。密钥只写，数据库加密，不返回明文或密文。
- `PUT /connections/:id` 传 version、enabled、protocol，可选 api_key。更换密钥或协议会停用关联应用并撤销授权。仅切换连接启停保留授权。名称、地址、平台不可更改。`DELETE /connections/:id?version=N` 仅允许删除未使用的动态连接。
- `GET /resources` 传 connection_name，RAGFlow 另传 kind、page、page_size。返回 protocol、list、has_more。仅请求上游只读元数据。Dify 协议为 dify，RAGFlow 的 auto 仅用于探测，绑定前明确选择 v1 或 legacy。资源含 id、name、kind 和 fields（name、label、type、required、options、default、max_length）。不根据执行错误切换协议重试。
- 资源发现同时返回 connection_id 和 connection_version，向导保存应用时带回，期间连接发生变更返回 409。静态连接两项均为 0。保存 Dify 应用时传 sync_fields=true 同步表单，可在 constants 中设非敏感固定值（字符串键值，省略保留，空对象清空，换目标不继承）。工作台返回 synced 和需要用户填写的 fields，支持 text、paragraph、select、number。上游改表单后须重新同步。旧版未同步的工作流仍只传 query。
- 应用返回 input_remaining，表示 16000 字扣除固定值后可由用户填写的参数字数，工作流 query 单独计算。保存时为其余必填项预留最短有效输入。query 会保存为问题，首问也用于生成会话标题。
- `POST /apps/:id/test` 不传参沿用原连接测试。传 JSON `{"diagnose":true}` 进行只读诊断，返回 enabled、protocol、connection（ok 或安全错误码）、schema（none、current、changed、unsynced、unsupported）、granted（已分配角色）。可同时传 user_id 和 dept_id（0 为无部门），member_checked 为 true 时 menu、workspace、stream、visible 分别表示工作台页面及使用按钮、工作台读取接口、发送接口、应用角色授权。诊断不修改授权、不代替成员调用模型，所有实际调用仍重新校验。
- `GET /calls` 按 days（1、7、30 个自然日）、keyword、request_id（UUID 精确匹配）、app_id、dept_id、status 组合筛选，返回列表、汇总及筛选选项。非超级管理员的应用筛选项取当前部门在所选日期范围内最后一次调用时的应用名称。状态为 running、succeeded、failed、timeout、cancelled 或 unknown。未取得的 tokens 为 null，汇总仅累加已知值，unknown_tokens 为用量未知条数。超时未确认的记录按未知处理，不重放。
- 调用记录的 error_code 只含分类，如 auth、rate_limit、not_found、schema、protocol、connection、upstream、deadline、cancelled、incomplete。并发或额度限制在请求登记前拒绝，返回 429，提示区分用户并发、应用并发与个人日限额，日限额于北京时间零点重置，不会代为重试。

新客户端发送时带上工作台返回的应用版本 app_version，避免旧草稿被发往已经变更的目标。版本不一致时在请求登记前返回 409。旧客户端可省略该字段，已有会话仍按创建时的版本和上游身份校验。

### SSE 协议

仅发送路由使用 SSE。解析、校验或建立 RPC 流失败时返回统一 JSON 错误。首帧前因鉴权或请求登记被明确拒绝时也返回 JSON 错误。开流后使用 JSON 数据帧，`meta` 含 request_id 和 thread_id，`delta` 含预览文本 text，`done` 含持久化后的完整 message，`error` 含安全错误提示 message。上游可能修订回答或引用，客户端以 `done.message` 为准，空回答不能确认成功。注释心跳不改变业务状态。

仅当有效的 `done` 帧写入并刷新成功，HTTP 操作审计才记为成功。写入或刷新失败立即取消上游，模型调用结果和用量按实际执行情况独立记录。日志中禁止记录对话内容、连接密钥或上游原始报错。

## 链路限制

- Nginx 最大 14 MiB JSON 请求体，原文件仍限 10 MiB。代理读取超时 125 秒，AI RPC 上限 120 秒，业务模型调用上限 90 秒；App 邮件 HTTP/RPC/服务端为 20/15/12 秒，SMTP 内部 10 秒。
- 对象存储、file-rpc、API FileRpc、上传 HTTP 和前端上传预算分别为 30/35/40/45/50 秒。取消或超时不保证存储操作回滚，由引用和补偿机制核对。
- `TrustedProxies` 为显式 IP/CIDR 列表，默认空。仅 TCP 对端命中时解析 X-Forwarded-For，自右向左取首个不可信地址；无该头时可使用合法单 IP 的 X-Real-IP，坏链回退 TCP 对端。

维护入口见[根规范](../AGENTS.md)、[后端规范](../go-zero-admin/AGENTS.md)和[前端规范](../go-zero-admin-react/AGENTS.md)。
