package dbschema

import "fmt"

// RequiredVersion 随初始化 SQL 及迁移同步维护，避免旧应用误接入更高版本的数据库。
const RequiredVersion = 13

// ReadyQuery 同时排除空表、重复状态行、dirty 和版本不一致。
var ReadyQuery = fmt.Sprintf("SELECT (COUNT(*)=1 AND COUNT(CASE WHEN version=%d AND dirty=0 THEN 1 END)=1) AS ready FROM schema_migrations", RequiredVersion)
