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
	"000002_baseline.down.sql": "32131883bd432ee91825ba99fb1b58a7d4f903391caea8502ccff2928e29c46c",
	"000003_v1_0_1.down.sql":   "e7d5a98930358c99cfe0445d10b5641ba06da1d6617fb7e7cf01526aec94f3d3",
	"000003_v1_0_1.up.sql":     "6ca409c36a01527be14534ab8ed24d82c92599b8fd0b7a897159c43d730d5623",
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
