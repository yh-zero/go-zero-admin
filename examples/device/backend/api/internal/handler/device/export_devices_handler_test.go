package device

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"go-zero-admin/application/admin/rpc/adminpb"
)

func TestDeviceExportCSV(t *testing.T) {
	rows := []*adminpb.DeviceInfo{{AssetCode: "+code", Name: "=1,2", DeptId: 3, OwnerId: 4}}
	var buf bytes.Buffer
	if err := writeDevices(&buf, rows); err != nil || !strings.HasSuffix(buf.String(), "'+code,\"'=1,2\",3,4\n") {
		t.Fatal("CSV 公式与分隔符转义不正确", err)
	}
	if err := writeDevices(deviceBrokenWriter{}, rows); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("未传播下载错误", err)
	}
}

type deviceBrokenWriter struct{}

func (deviceBrokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
