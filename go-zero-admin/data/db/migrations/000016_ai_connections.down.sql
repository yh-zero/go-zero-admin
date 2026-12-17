-- 不允许回退时丢失连接、密钥或应用参数。
CREATE TEMPORARY TABLE ai_connection_guard (id int PRIMARY KEY);
INSERT INTO ai_connection_guard VALUES (1);
INSERT INTO ai_connection_guard SELECT 1 FROM ai_connection LIMIT 1;
INSERT INTO ai_connection_guard SELECT 1 FROM ai_app WHERE connection_id<>0 OR input_config IS NOT NULL LIMIT 1;
INSERT INTO ai_connection_guard SELECT 1 FROM ai_thread WHERE upstream_user<>'' LIMIT 1;
DROP TEMPORARY TABLE ai_connection_guard;

DELETE FROM sys_permission WHERE api_id BETWEEN 213 AND 217;
DELETE FROM sys_api WHERE id BETWEEN 213 AND 217;
UPDATE sys_policy_state SET revision=revision+1 WHERE id=1;
ALTER TABLE ai_app DROP KEY idx_app_connection, DROP COLUMN input_config, DROP COLUMN connection_id;
DROP TABLE ai_connection;
ALTER TABLE ai_thread DROP COLUMN upstream_user;
