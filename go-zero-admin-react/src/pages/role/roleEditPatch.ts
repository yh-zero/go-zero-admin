import type { CreateRoleReq, RoleInfo, UpdateRoleReq } from '../../api/types';

export function buildRoleEditPatch(original: RoleInfo, values: CreateRoleReq): UpdateRoleReq {
  const patch: UpdateRoleReq = {};
  for (const field of ['name', 'description'] as const) {
    if (values[field] !== undefined && values[field] !== original[field]) patch[field] = values[field];
  }
  for (const field of ['sort', 'status'] as const) {
    if (values[field] !== undefined && values[field] !== original[field]) patch[field] = values[field];
  }
  for (const field of ['data_scope', 'read_data_scope', 'write_data_scope', 'export_data_scope'] as const) {
    if (values[field] !== undefined && values[field] !== original[field]) {
      patch[field] = values[field];
      (patch.expected_scope_values ??= {})[field] = original[field];
    }
  }
  return patch;
}
