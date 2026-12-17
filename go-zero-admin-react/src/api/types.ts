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
export interface CreateUserReq extends UpdateUserReq { username: string; password: string }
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

// ===== AI 会话与工作流 =====
export type AiMessageStatus = 'running' | 'succeeded' | 'failed';
export type AiTaskStatus = 'pending' | 'running' | 'pending_approval' | 'succeeded' | 'failed' | 'rejected' | 'cancelled';
export interface AiConversationInfo {
  id: number; title: string; user_id: number; message_count: number; created_at: number; updated_at: number;
  pinned: boolean;
}
export interface AiChatMessage {
  id: number; role: string; content: string; tool_calls: string; tokens: number; created_at: number;
  kb_id?: number; doc_id?: number; grounded?: boolean;
  status: AiMessageStatus; error: string;
  sources: AiSearchKbHit[]; feedback: AiMessageFeedback; feedback_note: string;
}
export interface AiWorkflowInfo {
  id: number; name: string; definition: string; interval_seconds: number; enabled: number;
  next_run_at: number; created_by: number; created_at: number; updated_at: number;
  step_count: number; revision: number;
}
export interface AiTaskInfo {
  id: number; workflow_id: number; conversation_id: number; status: AiTaskStatus; input: string;
  result: string; error: string; approved_by: number; created_at: number; completed_at: number; next_step: number;
  steps: AiWorkflowStepInfo[]; updated_at: number; request_id: string;
  title: string; workflow_name: string; input_summary: string; definition: string;
}
export interface AiWorkflowStepUsage {
  scope: 'chat'; prompt_tokens: number; completion_tokens: number; total_tokens: number; complete: boolean;
}
export interface AiWorkflowStepInfo {
  index: number; id: string; name: string; tool: string; input: string; status: 'pending_approval' | 'running' | 'succeeded' | 'failed' | 'cancelled';
  output: string; error: string; started_at: number; completed_at: number; usage?: AiWorkflowStepUsage | null;
}
export interface AiToolInfo { name: string; description: string; parameters_schema: string }
export interface AiCapabilities { retrieval_configured: boolean; analysis_configured: boolean; ingestion_mode: string }
export interface AiListToolsResp { list: AiToolInfo[]; capabilities: AiCapabilities }
export interface AiConversationResp { conversation: AiConversationInfo }
export interface AiGetConversationReq { before_id?: number; page_size?: number }
export interface AiGetConversationResp extends AiConversationResp {
  messages: AiChatMessage[]; has_more: boolean; next_before_id: number;
}
// 同一逻辑提交重试必须复用 request_id；用户有意发起新调用时由调用者生成新的 UUID。
export interface AiSendMessageReq { request_id: string; conversation_id: number; content: string; kb_id?: number; doc_id?: number; grounded?: boolean }
export interface AiListConversationsReq extends PageParams { query?: string }
export interface AiUpdateConversationReq { title?: string; pinned?: boolean }
export type AiMessageFeedback = '' | 'helpful' | 'irrelevant_source' | 'missing_knowledge';
export interface AiMessageFeedbackReq { feedback: AiMessageFeedback; note: string }
export interface AiSendMessageResult {
  conversation_id: number; conversation: AiConversationInfo | null;
  user_message: AiChatMessage; ai_message: AiChatMessage;
}
export interface AiStreamMeta { conversation_id: number; user_message_id: number; ai_message_id: number }
export interface AiStreamDone { tokens: number; usage_complete: boolean; result: AiSendMessageResult }
export interface AiCreateWorkflowReq { name: string; definition: string; interval_seconds?: number }
export interface AiUpdateWorkflowReq { expected_revision: number; name?: string; definition?: string; interval_seconds?: number; enabled?: 0 | 1 }
export interface AiWorkflowResp { workflow: AiWorkflowInfo }
export interface AiWorkflowRevisionInfo {
  id: number; workflow_id: number; revision: number; name: string; definition: string;
  interval_seconds: number; enabled: number; step_count: number; created_at: number;
}
export interface AiWorkflowRevisionResp { revision: AiWorkflowRevisionInfo }
export interface AiRestoreWorkflowRevisionReq { expected_revision: number }
export interface AiRunWorkflowReq { request_id: string; input?: string }
export interface AiRunDraftReq extends AiRunWorkflowReq { name: string; definition: string }
export interface AiListWorkflowsReq extends PageParams { query?: string }
export interface AiRunWorkflowResp { task_id: number; status: AiTaskStatus }
export interface AiListTasksReq extends PageParams { status?: AiTaskStatus; workflow_id?: number; query?: string }
export interface AiGetTaskReq { meta_only?: boolean }
export interface AiTaskResp { task: AiTaskInfo }
export interface AiApproveTaskReq { expected_step: number }
export interface AiRejectTaskReq extends AiApproveTaskReq { reason: string }
export type AiKbFeedbackKind = 'helpful' | 'incorrect_answer' | 'missing_knowledge' | 'irrelevant_source';
export type AiKbFeedbackStatus = 'pending' | 'accepted' | 'dismissed';
export interface AiKbFeedbackReview {
  answerable: boolean; expected_answer: string; required_facts: string[];
  evidence: { source_index: number; quote: string }[]; reason: string;
}
export interface AiKbFeedbackInfo {
  id: number; kb_id: number; task_id: number; step_index: number; feedback: AiKbFeedbackKind;
  note: string; status: AiKbFeedbackStatus; revision: number; question: string; answer: string;
  snapshot: string; review: AiKbFeedbackReview | null; created_at: number; updated_at: number; reviewed_at: number;
}
export interface AiKbFeedbackResp { feedback: AiKbFeedbackInfo }
export interface AiTaskFeedbackResp { list: AiKbFeedbackInfo[] }
export interface AiSetTaskFeedbackReq {
  step_index: number; expected_revision: number; feedback: AiKbFeedbackKind; note: string;
}
export interface AiListKbFeedbackReq extends PageParams { status?: AiKbFeedbackStatus | 'all' }
export interface AiReviewKbFeedbackReq {
  expected_revision: number; status: 'accepted' | 'dismissed'; review: AiKbFeedbackReview;
}
// 知识库（Qdrant 向量检索；归属与状态语义见契约"AI 知识库与向量检索"）
export interface AiKbInfo {
  id: number; name: string; description: string; owner_id: number;
  doc_count: number; chunk_count: number; created_at: number; updated_at: number;
  ready_count: number; pending_count: number; failed_count: number;
}
export interface AiKbDocInfo {
  id: number; kb_id: number; title: string; status: 'pending' | 'ready' | 'failed'; error: string;
  chunk_count: number; embedding_model: string; created_at: number; updated_at: number;
  version: number; stage: 'queued' | 'embedding' | 'indexing' | 'ready' | 'failed';
}
export interface AiCreateKbReq { name: string; description?: string }
export interface AiUpdateKbReq { name?: string; description?: string }
export interface AiKbResp { kb: AiKbInfo; capabilities: AiCapabilities }
export interface AiListKbsReq extends PageParams { query?: string }
export interface AiKbChoice { id: number; name: string }
export interface AiListKbsResp extends PageResult<AiKbInfo> { capabilities: AiCapabilities }
export interface AiListKbDocsReq extends PageParams { query?: string; status?: AiKbDocInfo['status']; meta_only?: boolean }
export interface AiListKbDocsResp extends PageResult<AiKbDocInfo> { page_signature?: string; ready_count: number; pending_count: number; failed_count: number }
export interface AiKbIngestReq { request_id: string; batch_id?: string }
export interface AiCreateKbDocReq extends AiKbIngestReq { title: string; content: string }
export interface AiKbDocResp { doc: AiKbDocInfo; job_id: number; batch_id: string }
export interface AiKbDocDetailResp { doc: AiKbDocInfo; content: string }
export interface AiUpdateKbDocReq extends AiCreateKbDocReq { expected_version: number }
export interface AiSearchKbReq { query: string }
export interface AiSearchKbHit {
  chunk_id: number; kb_id: number; doc_id: number; doc_version?: number; doc_title: string; snippet: string; score: number;
}
export interface AiSearchKbResp { list: AiSearchKbHit[]; elapsed_ms: number }
export type AiKbIngestJobStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'reused';
export interface AiKbIngestBatchInfo {
  id: string; kb_id: number; stopped: boolean; total: number; queued: number; running: number;
  succeeded: number; failed: number; cancelled: number; reused: number; created_at: number; updated_at: number;
}
export interface AiKbIngestJobInfo {
  id: number; request_id: string; doc_id: number; operation: 'create' | 'update' | 'retry'; status: AiKbIngestJobStatus;
  error: string; doc: AiKbDocInfo | null; created_at: number; updated_at: number;
}
export interface AiKbImportResp { batch: AiKbIngestBatchInfo; list: AiKbIngestJobInfo[] }
export interface AiKbEvaluationDatasetInfo { key: string; name: string; sha256: string; dataset: string }
export interface AiKbEvaluationDatasetsResp { list: AiKbEvaluationDatasetInfo[] }
export type AiKbEvaluationStatus = 'pending' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'unknown';
export interface AiStartKbEvaluationReq { request_id: string; dataset_key: string; dataset_sha256: string; group_key: string; case_ids: string[]; dataset_snapshot?: string }
export interface AiListKbEvaluationsReq extends PageParams { status?: AiKbEvaluationStatus | 'all'; request_id?: string }
export interface AiKbEvaluationInfo {
  id: number; kb_id: number; request_id: string; dataset_key: string; dataset_sha256: string; group_key: string;
  status: AiKbEvaluationStatus; case_count: number; completed_count: number; failed_count: number;
  stop_requested: boolean; corpus_verified: boolean; error: string; snapshot: string; bindings: string; context: string;
  observations: string; observations_sha256?: string; created_at: number; updated_at: number; started_at: number; completed_at: number;
}
export interface AiKbEvaluationResp { evaluation: AiKbEvaluationInfo }

// 供应商请求账本：仅新账本起算，原消息与步骤用量不重复累加。
export type AiUsageSource = 'chat' | 'analysis' | 'kb_search' | 'kb_ingest' | 'evaluation';
export type AiUsageStatus = 'reserved' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'unknown' | 'not_sent';
export type AiUsageState = 'unknown' | 'partial' | 'complete' | 'invalid';
export interface AiUsageQuery extends PageParams { from_day?: string; to_day?: string; source?: AiUsageSource; operation?: 'chat' | 'embedding'; provider?: string; model?: string; status?: AiUsageStatus; usage_state?: AiUsageState; }
export interface AiUsageAdminQuery extends AiUsageQuery { user_id?: number; }
export interface AiUsageCounters { confirmed_requests: number; reserved_requests: number; not_sent_requests: number; uncertain_requests: number; succeeded_requests: number; failed_requests: number; cancelled_requests: number; complete_requests: number; partial_requests: number; unknown_requests: number; invalid_requests: number; known_prompt_tokens: number; known_completion_tokens: number; known_embedding_tokens: number; known_total_tokens: number; }
export interface AiUsageGroup extends AiUsageCounters { source: string; operation: string; provider: string; model: string; }
export interface AiUsageSummaryInfo extends AiUsageCounters { period: { from_day: string; to_day: string; timezone: string }; recording_started_at: number; groups: AiUsageGroup[]; }
export interface AiUsageSummaryResp { summary: AiUsageSummaryInfo; }
export interface AiUsageCallInfo { id: number; attempt_id: string; owner_id: number; source: string; operation: string; request_id: string; source_id: number; step_index: number; batch_index: number; provider: string; model: string; quota_day: string; quota_charged: boolean; dispatch_confirmed: boolean; status: AiUsageStatus; usage_state: AiUsageState; prompt_tokens?: number; completion_tokens?: number; total_tokens?: number; http_status: number; provider_request_id: string; error_code: string; started_at: number; dispatched_at: number; completed_at: number; }
export interface AiUsagePolicyInfo { owner_id: number; quota_day: string; daily_request_limit: number; used_requests: number; remaining_requests: number; unlimited: boolean; inherited: boolean; daily_token_warning: number; known_tokens: number; warning_reached: boolean; incomplete_requests: number; version: number; global_concurrent_limit: number; active_calls: number; active_known: boolean; }
export interface AiUsagePolicyResp { policy: AiUsagePolicyInfo; }
export interface AiSetUsagePolicyReq { expected_version: number; daily_request_limit?: number; daily_token_warning?: number; global_concurrent_limit?: number; inherit_default?: boolean; }
