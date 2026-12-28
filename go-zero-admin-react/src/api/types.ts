// REST 字段以共享契约和已核对的后端生成类型为准。
export interface ApiResp<T = unknown> { code: number; msg: string; result?: T }
export interface PageParams { page?: number; page_size?: number }
export interface PageResult<T> { list: T[]; total: number }
export interface ListResult<T> { list: T[] }
export interface LoginReq { username: string; password: string; captcha_id?: string; captcha?: string }
export interface LoginResp {
  access_token: string; expires_at: number; refresh_token: string; refresh_expires_at: number; session_id: string;
}
export interface DeviceSession {
  id: string; device_name: string; ip: string; user_agent: string;
  created_at: number; last_seen_at: number; expires_at: number; is_current: boolean;
}
export interface CaptchaResp { enabled: boolean; captcha_id: string; image_base64: string; expires_at: number }
// 旧版接口省略 perm_codes，当前接口无按钮权限时明确返回 []。
export interface MyMenusResp extends ListResult<MenuInfo> { perm_codes?: string[] }
export interface MenuInfo {
  id: number; parent_id: number; title: string; name: string; type: number;
  path: string; component: string; perm_code: string; icon: string;
  sort: number; visible: boolean; status: number; created_at: number; children?: MenuInfo[]; api_ids?: number[];
}
export interface CreateMenuReq {
  parent_id?: number; title: string; name?: string; type: number; path?: string;
  component?: string; perm_code?: string; icon?: string; sort?: number; visible?: boolean; status?: number; api_ids?: number[];
}
export type UpdateMenuReq = Partial<{ [K in keyof CreateMenuReq]: CreateMenuReq[K] | null }>
  & { expected_values?: Partial<CreateMenuReq> };
export interface GetMenuListReq extends PageParams { parent_id?: number; type?: number }
export interface GetMenuTreeReq { type?: number; status?: number }
export interface UserInfo {
  id: number; username: string; nickname: string; real_name: string; email: string; phone: string;
  dept_id: number; dept_name: string; avatar_file_id: number; avatar_url: string; gender: number; status: number;
  remark: string; last_login_at: number; last_login_ip: string; failed_login_count: number; locked_until: number;
  created_at: number; updated_at: number;
  role_ids: number[];
}
export interface UserDetail extends UserInfo { role_bindings_version: string }
export interface SecurityEventInfo {
  id: number; action: string; result: number; ip: string; user_agent: string; detail: string; created_at: number;
}
export interface GetSecurityEventsReq extends PageParams { action?: string }
export interface SecurityEventsResp extends PageResult<SecurityEventInfo> { abnormal_count: number }
export interface UpdateUserReq {
  nickname?: string; real_name?: string; email?: string; phone?: string; dept_id?: number;
  avatar_file_id?: number; gender?: number; status?: number; remark?: string; role_ids?: number[];
  expected_role_bindings_version?: string;
}
export interface CreateUserReq extends Omit<UpdateUserReq, 'expected_role_bindings_version'> { username: string; password: string }
export interface GetUserListReq extends PageParams { username?: string; nickname?: string; dept_id?: number; status?: number }
export interface UserPermissionCheck {
  key: string; label: string; ui_granted: boolean; ui_roles: string[];
  api_allowed: boolean; api_role: string; api_domain: string;
}
export interface UserEffectivePermissions {
  dept_id: number; depts: Array<{ id: number; name: string }>; enabled: boolean;
  roles: Array<{ code: string; domain: string; data_scope: string } & UserActionScopes>;
  items: UserPermissionCheck[]; data_scopes: string[]; visible_user_count: number;
  visible_users?: Array<{ id: number; username: string }>;
}
export interface UserImportReq {
  csv: string; confirm?: boolean; row_numbers?: number[];
}
export interface UserImportRow {
  row: number; username: string; dept_id: number;
  status: 'ready' | 'invalid' | 'created' | 'failed'; message: string;
}
export interface UserImportResp { rows: UserImportRow[]; created: number }

export interface NotificationInfo {
  id: number; title: string; content: string; level: 'info' | 'success' | 'warning' | 'error'; link: string;
  audience_type: 'ALL' | 'USER' | 'DEPT' | 'ROLE'; audience_id: number; publish_at: number; expire_at: number;
  status: 'draft' | 'published' | 'offline'; created_at: number; updated_at: number; is_read: boolean;
}
export interface ListMyNotificationsReq extends PageParams { unread_only?: boolean; unread_count_only?: boolean }
export interface ListMyNotificationsResp extends PageResult<NotificationInfo> { unread_count: number }
export interface ListNotificationsReq extends PageParams { status?: string }
export interface CreateNotificationReq {
  title: string; content: string; level?: NotificationInfo['level']; link?: string;
  audience_type: NotificationInfo['audience_type']; audience_id?: number; publish_at?: number; expire_at?: number;
}
export interface ExportTaskInfo {
  id: number; type: 'users' | 'audit'; status: 'pending' | 'running' | 'succeeded' | 'failed';
  params: string; result_name: string; total_rows: number; error: string;
  created_at: number; started_at: number; completed_at: number;
}
export interface CreateExportTaskReq { type: ExportTaskInfo['type']; params?: string }
export interface CreateExportTaskResp { task: ExportTaskInfo }
export interface ListExportTasksReq extends PageParams { status?: string }
export interface ChangePasswordReq { old_password: string; new_password: string }
export interface DeptInfo {
  id: number; parent_id: number; name: string; leader: string; leader_user_id: number;
  member_count: number; members_visible: boolean; phone: string; email: string;
  sort: number; status: number; path: string; created_at: number;
}
export type MyDeptInfo = Pick<DeptInfo, 'id' | 'name'>;
export interface GetDepartmentDirectoryReq extends PageParams { keyword?: string }
export interface DepartmentDirectoryMember { id: number; name: string; is_leader: boolean }
export interface GetDepartmentDirectoryResp extends PageResult<DepartmentDirectoryMember> { dept_name: string }
export interface CreateDeptReq {
  parent_id?: number; name: string; leader?: string; leader_user_id?: number;
  phone?: string; email?: string; sort?: number; status?: number;
}
export type UpdateDeptReq = Partial<CreateDeptReq>;
export interface GetDeptTreeReq { status?: number }
export interface UserActionScopes {
  read_data_scope: string; write_data_scope: string; export_data_scope: string;
}
export interface RoleInfo extends UserActionScopes {
  id: number; name: string; code: string; description: string; data_scope: string; sort: number;
  status: number; menu_ids: number[]; user_count: number; created_at: number; updated_at: number;
}
export interface CreateRoleReq extends Partial<UserActionScopes> {
  name: string; code: string; description?: string; data_scope?: string; sort?: number; status?: number; menu_ids?: number[];
}
export interface RoleMenuImpact {
  bound_user_count: number; departments: { id: number; name: string; user_count: number }[];
  hidden_department_count: number; has_global_binding: boolean; has_unassigned_binding: boolean; snapshot: string;
}
export interface UpdateRoleMenusReq { menu_ids: number[]; expected_menu_ids: number[]; expected_impact_snapshot?: string }
export type UpdateRoleReq = Partial<{ [K in Exclude<keyof CreateRoleReq, 'menu_ids'>]: CreateRoleReq[K] | null }>
  & { expected_scope_values?: Partial<Pick<RoleInfo, 'data_scope' | keyof UserActionScopes>> }
  & ({ menu_ids?: null } | Pick<UpdateRoleMenusReq, 'menu_ids' | 'expected_menu_ids'>);
export interface GetRoleListReq extends PageParams { name?: string; code?: string; status?: number }
export interface DictItem { label: string; value: string; sort: number }
export interface DictInfo {
  id: number; name: string; code: string; items: DictItem[]; description: string;
  status: number; created_at: number; updated_at: number;
}
export interface CreateDictReq { name: string; code: string; items?: DictItem[]; description?: string; status?: number }
export type UpdateDictReq = Partial<{ [K in keyof CreateDictReq]: CreateDictReq[K] | null }>
  & { expected_values?: Partial<CreateDictReq> };
export interface GetDictListReq extends PageParams { name?: string; code?: string; status?: number }
export interface ApiInfo { id: number; group: string; method: string; path: string; title: string; created_at: number }
export interface GetApiListReq extends PageParams { group?: string; method?: string; path?: string }
export interface SyncApiResp { added: number; updated: number; removed: number }
export interface FileInfo {
  id: number; bucket: string; object_key: string; original_name: string; ext: string; mime: string; size: number;
  visibility: string; ref_count: number; uploader_id: number; uploader_name: string; sha256: string;
  url?: string; created_at: number; cleanup_pending?: boolean;
}
export interface GetFileListReq extends PageParams {
  visibility?: string; uploader_id?: number; include_cleanup_pending?: boolean; cleanup_pending_only?: boolean;
  name?: string; mime?: string; ext?: string; min_size?: number; max_size?: number; start_time?: number; end_time?: number;
}
export interface FileReferenceInfo { id: number; ref_type: string; ref_id: number; created_by: number; created_at: number }
export interface FileDetailResp { file: FileInfo; references: FileReferenceInfo[] }
export interface FileStatsResp {
  total_files: number; total_bytes: number; public_files: number; public_bytes: number;
  private_files: number; private_bytes: number; cleanup_pending_files: number; cleanup_pending_bytes: number;
}
export interface FileURLResp { url: string; expires_at: number }
export interface UploadFileReq {
  name: string; content_base64: string; scene: 'common' | 'avatar' | 'doc'; visibility: 'public' | 'private';
}
export interface UploadFileResp { file: FileInfo }
export interface AuditLogInfo {
  id: number; user_id: number; dept_id?: number | null; username: string; module: string; action: string; method: string;
  path: string; result: number; error_msg: string; ip: string; user_agent: string; duration_ms: number; created_at: number;
}
export interface GetAuditLogListReq extends PageParams {
  module?: string; action?: string; user_id?: number; result?: number; username?: string;
  method?: string; path?: string; ip?: string; start_time?: number; end_time?: number;
  min_duration_ms?: number; max_duration_ms?: number;
}
export interface ProfileInfo {
  id: number; username: string; nickname: string; real_name: string; email: string;
  phone: string; avatar_url: string; avatar_file_id: number; gender: number; dept_name: string; is_super_admin: boolean;
}
export interface UpdateProfileReq {
  nickname?: string; real_name?: string; email?: string; phone?: string; avatar_file_id?: number; gender?: number;
}
export type AppUserStatus = 'pending' | 'active' | 'disabled' | 'rejected';
export interface AppUserInfo {
  id: number; account: string; identity_kind: string; nickname: string;
  avatar_file_id: number; avatar_url: string; status: AppUserStatus; review_reason: string;
  email_verified: boolean; phone_verified: boolean; last_login_at: number; created_at: number;
}
export interface AppAdminUserInfo extends AppUserInfo { remark: string }
export interface UpdateAppUserReq { nickname?: string; remark?: string }
export interface AppMembershipPlan { label: string; value: string }
export interface GetAppUserListReq extends PageParams { account?: string; status?: AppUserStatus }
export interface ReviewAppUserReq { status: AppUserStatus; reason?: string; expected_status: AppUserStatus; expected_reason: string }
export interface AppMembershipInfo {
  id: number; user_id: number; plan_code: string; benefits: string; request_id: string;
  granted_by: number; granted_by_admin: boolean; starts_at: number; expires_at: number;
  revoked: boolean; revoked_at: number; created_at: number;
}
export interface GetAppMembershipListReq extends PageParams {
  user_id?: number; plan_code?: string; active_only?: boolean;
}
export interface GrantAppMembershipReq {
  user_id: number; plan_code: string; benefits?: string; request_id: string; duration_days: number;
}
export type AppFeedbackStatus = 'pending' | 'resolved';
export interface AppFeedbackInfo {
  id: number; user_id: number; account: string; nickname: string; content: string; reply: string;
  status: AppFeedbackStatus; created_at: number; updated_at: number;
}
export interface GetAppFeedbackListReq extends PageParams { user_id?: number; status?: AppFeedbackStatus }
export interface UpdateAppFeedbackReq { reply?: string; status?: AppFeedbackStatus }

// ===== 租户管理（仅平台栈） =====
export interface TenantInfo {
  id: number;
  instance_id: string;
  slug: string;
  domain: string;
  compose_project: string;
  status: string; // creating | active | stopped | error
  error_msg: string;
  admin_account_ready: boolean;
  created_by: number;
  created_at: number;
  updated_at: number;
}
export interface GetTenantListReq extends PageParams { status?: string }
export interface GetTenantResp { tenant: TenantInfo }
export interface CreateTenantReq {
  slug: string;
  admin_username?: string;
  admin_password?: string;
}
export interface CreateTenantResp {
  tenant: TenantInfo;
  admin_password: string; // 仅此一次返回
}

// ===== AI 应用 =====
export type AiPlatform = 'dify' | 'ragflow';
export type AiKind = 'chat' | 'workflow' | 'retrieval';
export type AiProtocol = 'dify' | 'auto' | 'legacy' | 'v1';
export interface AiConnection {
  id: number; name: string; platform: AiPlatform; base_url: string; protocol: AiProtocol; enabled: boolean; version: number;
}
export interface AiConnections extends ListResult<AiConnection> { editable: boolean; allowed_bases: string[] }
export type AiCreateConnectionReq = Omit<AiConnection, 'id' | 'version'> & { api_key: string; test_only?: boolean };
export type AiUpdateConnectionReq = Pick<AiConnection, 'enabled' | 'protocol' | 'version'> & { api_key?: string };
export interface AiField {
  name: string; label: string; type: 'text' | 'paragraph' | 'select' | 'number';
  required: boolean; options: string[]; default: string; max_length: number;
}
export interface AiResource { id: string; name: string; kind: AiKind; fields: AiField[] }
export interface AiResources extends ListResult<AiResource> {
  protocol: AiProtocol; has_more: boolean; connection_id: number; connection_version: number;
}
export interface AiResourceQuery { connection_name: string; kind?: 'chat' | 'retrieval'; page: number; page_size: number }
export type AiStatus = 'running' | 'succeeded' | 'failed' | 'timeout' | 'cancelled' | 'unknown';
export interface AiApp {
  id: number; name: string; platform: AiPlatform; kind: AiKind; version: number; fields: AiField[]; synced: boolean;
  input_remaining: number;
}
export interface AiTestAppReq { diagnose?: boolean; user_id?: number; dept_id?: number }
export interface AiTestAppResp {
  enabled: boolean; protocol: string; connection: string; granted: boolean;
  schema: 'none' | 'current' | 'changed' | 'unsynced' | 'unsupported';
  member_checked: boolean; menu: boolean; workspace: boolean; stream: boolean; visible: boolean;
}
export interface AiManagedApp extends AiApp {
  connection_name: string; external_id: string; enabled: boolean; role_ids: number[]; constants: Record<string, string>;
}
export interface AiSaveAppReq {
  name: string; connection_name: string; kind: AiKind; external_id: string; enabled: boolean; version: number;
  sync_fields?: boolean; constants?: Record<string, string>;
  connection_id?: number; connection_version?: number;
}
export interface AiAppsQuery extends PageParams { keyword?: string; platform?: AiPlatform; enabled?: boolean }
export interface AiOption { id: number; name: string }
export interface AiOptions { connections: { name: string; platform: AiPlatform }[]; roles: AiOption[] }
export interface AiThread { id: number; app_id: number; app_version: number; title: string; updated_at: number }
export interface AiThreadsQuery extends PageParams { keyword?: string; before_updated_at?: number; before_id?: number }
export interface AiThreadQuery extends PageParams { before_id?: number }
export interface AiThreadsResp extends PageResult<AiThread> { has_more: boolean }
export interface AiSource { title: string; content: string }
export interface AiMessage {
  id: number; request_id: string; thread_id: number; question: string; answer: string;
  sources: AiSource[]; status: AiStatus; tokens: number | null; created_at: number;
}
export interface AiThreadResp extends PageResult<AiMessage> { thread: AiThread; has_more: boolean }
export interface AiSendMessageReq {
  request_id: string; app_id: number; app_version: number; thread_id?: number; question: string; inputs?: Record<string, string>;
}
export interface AiStreamMeta { request_id: string; thread_id: number }
export interface AiCall {
  id: number; request_id: string; thread_id: number; app_id: number; app_name: string;
  platform: AiPlatform; username: string; dept_name: string; status: AiStatus;
  latency_ms: number; tokens: number | null; error_code: string; created_at: number;
}
export interface AiCallsQuery extends PageParams {
  days: 1 | 7 | 30; keyword?: string; request_id?: string; app_id?: number; dept_id?: number; status?: AiStatus;
}
export interface AiCallsResp extends PageResult<AiCall> {
  summary: { succeeded: number; avg_latency_ms: number; tokens: number; unknown_tokens: number };
  apps: AiOption[]; departments: AiOption[];
}
