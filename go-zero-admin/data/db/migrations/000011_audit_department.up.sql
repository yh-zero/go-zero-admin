-- 历史操作发生时的部门无法从当前用户归属推断，保留 NULL。
ALTER TABLE sys_audit_log ADD COLUMN dept_id bigint unsigned DEFAULT NULL COMMENT '操作时部门ID，0 表示无部门，NULL 表示未记录' AFTER user_id;
