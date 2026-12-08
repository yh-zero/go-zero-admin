export const dataScopeOptions = [
  { value: 'ALL', label: '全部数据' },
  { value: 'DEPT_AND_CHILDREN', label: '本部门及下级' },
  { value: 'DEPT', label: '本部门' },
  { value: 'SELF', label: '仅本人' },
];

export const actionScopeFields = [
  { name: 'read_data_scope', label: '用户查询范围' },
  { name: 'write_data_scope', label: '用户写入范围' },
  { name: 'export_data_scope', label: '用户导出范围' },
] as const;

export const actionScopeOptions = [{ value: 'INHERIT', label: '继承基础范围' }, ...dataScopeOptions];
