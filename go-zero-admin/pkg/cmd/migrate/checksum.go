package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing/fstest"

	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// 已发布的升级和回退脚本均只追加。校验值随迁移程序编译，不能由挂载的 SQL 目录自行声明。
var publishedSQL = map[string]string{
	"000002_baseline.down.sql":                    "32131883bd432ee91825ba99fb1b58a7d4f903391caea8502ccff2928e29c46c",
	"000003_account_security.down.sql":            "477be1b5a9703100410cd18f60b191c9b635909facef4cf60f879350a9dd373c",
	"000003_account_security.up.sql":              "b427ad22b32fa8458574f5d7be3715fdffdf2354f1ce403dd6f2e8cfd4a53215",
	"000004_permission_completeness.down.sql":     "6e247041f98d3dad7483d928f6a77e06994775cde9232b11bfc8e3c4aeb650bb",
	"000004_permission_completeness.up.sql":       "ce34672f208ce030e3036c34572dee61553b870a3803c83425a7935ce240b91e",
	"000005_notification_export.down.sql":         "30b873d227d9a45c0e7c967abca1e34cc20967a3620d5a1705e42e8a43a5829c",
	"000005_notification_export.up.sql":           "96aea640d074e1797a6fa69723939087c0fbbe4250826592e05c7ef386480b6d",
	"000006_task_center_menu.down.sql":            "538a08c13015e7fa49df689b5136af65141d671ef951451ce3bb4ff7827df3b1",
	"000006_task_center_menu.up.sql":              "c0fbf2199883da5112c039210eed94dd64126fa83e948b3a82a2261988ecd277",
	"000007_delete_permission_check.down.sql":     "abc0e34c1b773a08964259a816cfa77f5396ecbc508bcefe7dc7d042cd2f38df",
	"000007_delete_permission_check.up.sql":       "2605734c2717c94f3960e86d821cc816bd43a57b96016e0511061fde89351d2d",
	"000008_casbin_subject_namespaces.down.sql":   "878b9bbaa23e6b1b0ada6a9a14b330c7191bd1ba75bd281525c835b91b9bf88c",
	"000008_casbin_subject_namespaces.up.sql":     "399fe72734cde3a45583e54f21e162f8b6c122b4aaf59af9e199acc942f87e35",
	"000009_user_action_scopes.down.sql":          "315e34c19fe936caf8593b4b7d1cdeb303a2d58939cc6ca7ca00b9e03d02171b",
	"000009_user_action_scopes.up.sql":            "5390e625b96b4b87f961c04814385cc1b91e4e50cd2f0aba96375737549472a4",
	"000010_runtime_recovery.down.sql":            "ac71a94b3a58b2f794742dab713bcaf32d807dd6ea580ed10bc9d60bf68ef803",
	"000010_runtime_recovery.up.sql":              "a6e23364d9655631bcf5f959d1bb23e1636fd01281d3f5d45b64b832abec7040",
	"000011_audit_department.down.sql":            "b0d4bb5240aad3f8b0ced332e29aebed94f4c7483e6049b93b133664a6220ffa",
	"000011_audit_department.up.sql":              "1d8b477f1dbff87d7d80115a92be68d6eb1342993548e2e1cdb39561f6d47cf1",
	"000012_export_retention.down.sql":            "0b611b5df0c1f149b21b52c6b3f42386ef50b1b1193427242160a1a54cf18a6b",
	"000012_export_retention.up.sql":              "39bf1b0c34135b7e7126e45068dbc5273b58c8c8b9736ae3cb3f2c895abf8e67",
	"000013_notification_retention.down.sql":      "97545492e549f80cd5f56751a365ccc138122050ab19395b836663ffc1e42354",
	"000013_notification_retention.up.sql":        "f2d1c68986c3221fc99c06fc8022f3027f3e96c37688bc55a3a5d14136d6f523",
	"000014_upload_cleanup_confirmation.down.sql": "f3756f52fd57d185fe7481678f62edc8f4c329be2f63e312d0b762cfd09ed603",
	"000014_upload_cleanup_confirmation.up.sql":   "7931b3fecae9a182761b7c28e221e0917d53f197ddd5fe4ee911ee8ec6c311a1",
	"000015_ai_gateway.down.sql":                  "84a0ebb41bcbb7a4ea6e4874bf64104619a48a9fb03d2ef582101f2cbfdfb4cd",
	"000015_ai_gateway.up.sql":                    "7dbdd28630b6fb9915e8145c57b3a3b3b454dcb163dc04b6d3f239851621a8ef",
	"000016_ai_connections.down.sql":              "cf4760b51392a0da5400a7cc94972fc85c1ccfbd6d11e475e1e789efa9eb5443",
	"000016_ai_connections.up.sql":                "0800b68267ac762f7e9911660dd68995adbda366f006becf92b98178e47438c6",
}

func sqlHash(body []byte) string {
	// Git 在 Windows 检出时可能转换换行。
	return fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))))
}

// golang-migrate 接受任意扩展名。只把清单内逐字节校验过的文件交给驱动，
// 避免驱动重新枚举备份文件，或等锁期间目录变化使实际执行内容偏离预检。
func publishedSource(dir string, requireAll bool) (source.Driver, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("打开迁移目录: %w", err)
	}
	files := make(fstest.MapFS)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") && !source.Regex.MatchString(name) {
			continue
		}
		want, ok := publishedSQL[name]
		if !ok {
			return nil, fmt.Errorf("框架迁移清单中不存在 %s，业务脚本请使用 -business", name)
		}
		body, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || sqlHash(body) != want {
			return nil, fmt.Errorf("已发布迁移 %s 不可读或 SHA256 不符，请恢复同版文件", name)
		}
		files[name] = &fstest.MapFile{Data: body}
	}
	if requireAll && len(files) != len(publishedSQL) {
		return nil, fmt.Errorf("发布迁移清单不完整，需要 %d 个文件，实际 %d 个", len(publishedSQL), len(files))
	}
	return iofs.New(files, ".")
}
