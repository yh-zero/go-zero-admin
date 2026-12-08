package casbinauth

// 映射数据库角色编码时沿用角色表的排序规则。启动加载与升级预检使用同一字段来源。
const PolicyRowColumns = `c.id,c.ptype,
 IF(c.ptype='p',COALESCE(r.code,c.v0),c.v0) AS v0,
 IF(c.ptype='g',COALESCE(r.code,c.v1),c.v1) AS v1,c.v2,c.v3,c.v4,c.v5`

const PolicyRowSource = ` FROM casbin_rule c
LEFT JOIN sys_role r ON r.code=IF(c.ptype='p',c.v0,c.v1) `
