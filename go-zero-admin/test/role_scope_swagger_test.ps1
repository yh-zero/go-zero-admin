$ErrorActionPreference = 'Stop'
$document = Get-Content -Raw -Encoding UTF8 (Join-Path $PSScriptRoot '../data/api/generated/admin.json') | ConvertFrom-Json
$routes = $document.paths
$fields = @('data_scope', 'read_data_scope', 'write_data_scope', 'export_data_scope')

$put = $routes.'/v1/sys/role/{id}'.put.parameters | Where-Object { $_.in -eq 'body' }
$old = $put.schema.properties.expected_scope_values
if ($old.type -ne 'object' -or 'expected_scope_values' -in $put.schema.required -or @($old.required | Where-Object { $_ }).Count) {
    throw '角色编辑应允许省略范围旧值对象，并支持仅指定被修改的键。'
}
foreach ($field in $fields) {
    if ($put.schema.properties.$field.type -ne 'string' -or $old.properties.$field.type -ne 'string') {
        throw "角色编辑缺少范围或对应原值字段 $field"
    }
}
$menuUpdate = $routes.'/v1/sys/role/{id}/menus'.post.parameters | Where-Object { $_.in -eq 'body' }
if ($put.schema.properties.expected_impact_snapshot -or $menuUpdate.schema.properties.expected_impact_snapshot.type -ne 'string') {
    throw '角色绑定影响快照应属于专用菜单授权入口。'
}

$list = $routes.'/v1/sys/user/list'.get.responses.'200'.schema.properties.list.items
$detail = $routes.'/v1/sys/user/{id}'.get.responses.'200'.schema.properties.user
if ($list.properties.role_bindings_version -or $detail.properties.role_bindings_version.type -ne 'string' -or
    'role_bindings_version' -notin $detail.required -or $detail.properties.role_ids.type -ne 'array' -or $list.properties.role_ids.type -ne 'array') {
    throw '用户概要和详情的角色集合及绑定版本声明不符合契约。'
}
$role = $routes.'/v1/sys/role/{id}'.get.responses.'200'.schema.properties
if ($role.role.properties.menu_ids.type -ne 'array' -or $role.menu_impact.properties.departments.type -ne 'array') {
    throw '角色菜单与影响部门应各自声明为数组。'
}
Write-Output '通过：Swagger 角色编辑原值、菜单快照及用户绑定版本契约。'
