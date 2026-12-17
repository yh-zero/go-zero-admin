package dbschema

import "fmt"

// RequiredVersion 随初始化 SQL 及迁移同步维护，避免旧应用误接入更高版本的数据库。
const RequiredVersion = 3

// 旧开发库也用过版本 3，用 v1.0.1 新增的表区分。基础版也会创建该表。
const HasReleaseSchema = "EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='ai_connection' AND table_type='BASE TABLE')"

// ReadyQuery 同时排除空表、重复状态行、dirty 和版本不一致。
var ReadyQuery = fmt.Sprintf("SELECT (COUNT(*)=1 AND COUNT(CASE WHEN version=%d AND dirty=0 THEN 1 END)=1 AND %s) AS ready FROM schema_migrations", RequiredVersion, HasReleaseSchema)
