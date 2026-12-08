ALTER TABLE sys_role
  ADD COLUMN read_data_scope varchar(32) NOT NULL DEFAULT 'INHERIT' COMMENT '用户查询范围，INHERIT 表示继承' AFTER data_scope,
  ADD COLUMN write_data_scope varchar(32) NOT NULL DEFAULT 'INHERIT' COMMENT '用户写入范围，INHERIT 表示继承' AFTER read_data_scope,
  ADD COLUMN export_data_scope varchar(32) NOT NULL DEFAULT 'INHERIT' COMMENT '用户导出范围，INHERIT 表示继承' AFTER write_data_scope;
