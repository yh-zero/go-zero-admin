package svc

import (
	"crypto/rand"
	"encoding/base64"
	"testing"

	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/application/ai/rpc/internal/model"
)

func TestConnectionAddressPolicy(t *testing.T) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(secret[:])
	for _, incomplete := range []config.Config{{InstanceId: "test"}, {ConnectionKey: key}} {
		var s ServiceContext
		s.configureKeys(incomplete)
		if s.Editable() || s.Allowed("dynamic", "https://api.example.test/v1") {
			t.Fatal("缺少实例标识或主密钥时不能管理动态连接")
		}
	}
	const internal = "http://dify-internal/v1"
	for _, preset := range []string{"", internal + "/"} {
		s := ServiceContext{Connections: map[string]Connection{"static": {}}}
		s.configureKeys(config.Config{InstanceId: "test", ConnectionKey: key, AllowedBases: preset})
		c := model.AiConnection{Id: 1, Name: "dynamic", Platform: "dify", Protocol: "dify", BaseUrl: "https://api.example.test/v1", Enabled: 1, Version: 1}
		if !s.Editable() || !s.Allowed(c.Name, c.BaseUrl) || s.Allowed("static", c.BaseUrl) {
			t.Fatal("公网 HTTPS 连接无需预设地址，且不得占用静态名称")
		}
		if s.Allowed(c.Name, internal) != (preset != "") {
			t.Fatal("仅允许精确匹配预设的内网地址")
		}
		for _, base := range []string{internal + "/other", "http://api.example.test/v1", "https://127.0.0.1/v1"} {
			if s.Allowed(c.Name, base) {
				t.Fatal("放行了未预设的 HTTP 或内网地址")
			}
		}
		var err error
		c.ApiKeyEncrypted, err = s.Seal(c, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Client(c); err != nil {
			t.Fatal("新建公网连接应能用于后续发现和调用", err)
		}
		c.BaseUrl = "https://other.example.test/v1"
		if _, err = s.Open(c); err == nil {
			t.Fatal("不可向其他地址复用已保存的凭据")
		}
	}
}
