-- 仅在设备示例目录被显式选中时执行。部门、归属和版本参与写入校验，其他资料可按需扩展。
CREATE TABLE biz_device (
  id bigint unsigned NOT NULL AUTO_INCREMENT,
  asset_code varchar(64) NOT NULL COMMENT '资产编号，软删除后保留',
  name varchar(128) NOT NULL,
  dept_id bigint unsigned NOT NULL,
  owner_id bigint unsigned NOT NULL,
  version bigint unsigned NOT NULL DEFAULT 1,
  created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  deleted_at datetime DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_device_asset (asset_code),
  KEY idx_device_dept (dept_id,deleted_at,id),
  KEY idx_device_owner (owner_id,deleted_at,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='设备管理示例';
