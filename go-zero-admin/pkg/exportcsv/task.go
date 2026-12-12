package exportcsv

import "encoding/json"

// MaxTaskBytes 与 sys_export_task.result_content 的 MEDIUMTEXT 字节上限一致。
const MaxTaskBytes = 1<<24 - 1

func ValidTaskParams(params string) bool {
	if params == "" {
		return true
	}
	if len(params) > 4096 {
		return false
	}
	var object map[string]json.RawMessage
	return json.Unmarshal([]byte(params), &object) == nil && object != nil
}
