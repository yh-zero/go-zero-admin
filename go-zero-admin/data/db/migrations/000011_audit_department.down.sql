-- 仅供开发恢复。回退会丢失新写入审计记录中的部门信息。
ALTER TABLE sys_audit_log DROP COLUMN dept_id;
