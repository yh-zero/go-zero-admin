package export

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/exportservice"
	"go-zero-admin/pkg/exportcsv"

	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type downloadServer struct {
	adminpb.UnimplementedExportServiceServer
	content string
}

func (s *downloadServer) DownloadExportTask(ctx context.Context, req *adminpb.DownloadExportTaskRequest) (*adminpb.DownloadExportTaskResponse, error) {
	if req.Id == 2 {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) < 20*time.Second {
			return nil, status.Error(codes.DeadlineExceeded, "客户端超时不足以覆盖服务端下载预算")
		}
	}
	return &adminpb.DownloadExportTaskResponse{Content: s.content, FileName: strings.Repeat("𠀀", 255)}, nil
}

func TestDownloadLargeCSV(t *testing.T) {
	for _, data := range []string{strings.Repeat(strings.Repeat("x", 512)+"\n", 10000), strings.Repeat("x", exportcsv.MaxTaskBytes)} {
		listener := bufconn.Listen(1 << 20)
		server := grpc.NewServer()
		adminpb.RegisterExportServiceServer(server, &downloadServer{content: data})
		go server.Serve(listener)
		t.Cleanup(server.Stop)
		conn, err := zrpc.NewClientWithTarget("passthrough:///test", zrpc.WithDialOption(grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		})))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Conn().Close() })
		client := exportservice.NewExportService(conn)
		if _, err := client.DownloadExportTask(t.Context(), &adminpb.DownloadExportTaskRequest{Id: 1}); status.Code(err) != codes.ResourceExhausted {
			t.Fatalf("预期默认上限拒绝: %v", err)
		}
		logic := NewDownloadExportTaskLogic(t.Context(), &svc.ServiceContext{Validator: svc.NewValidator(), ExportRpc: client})
		result, err := logic.DownloadExportTask(&types.DownloadExportTaskReq{Id: 2})
		if err != nil || result.GetContent() != data {
			t.Fatalf("无法完整下载 %d 字节: %v", len(data), err)
		}
	}
}
