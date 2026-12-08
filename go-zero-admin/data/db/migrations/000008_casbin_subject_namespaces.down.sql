ALTER TABLE sys_role DROP CHECK chk_sys_role_subject_code;
UPDATE sys_policy_state SET revision=revision+1 WHERE id=1;
