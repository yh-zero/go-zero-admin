-- 添加约束时由 MySQL 检查所有现有角色，包括软删除角色。有冲突则终止，保留原编码和绑定。
ALTER TABLE sys_role ADD CONSTRAINT chk_sys_role_subject_code CHECK (
  CHAR_LENGTH(code)>0 AND code<>'*' AND
  code NOT LIKE 'user:%' AND code NOT LIKE 'role:%' AND code NOT LIKE 'dept:%' AND
    NOT REGEXP_LIKE(code,'^[[:space:]]|[[:space:]]$|[[:cntrl:]]')
);
UPDATE sys_policy_state SET revision=revision+1 WHERE id=1;
