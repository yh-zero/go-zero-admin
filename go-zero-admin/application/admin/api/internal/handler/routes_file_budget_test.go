package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
	"go-zero-admin/application/admin/api/internal/config"
	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/file/rpc/client/fileservice"
	"go-zero-admin/application/file/rpc/filepb"
	"go-zero-admin/pkg/xerr"
	"google.golang.org/grpc"
)

const uploadBudgetBody = `{"name":"budget.txt","content_base64":"aGVsbG8=","scene":"doc","visibility":"private"}`

func TestFileUploadBodyLimits(t *testing.T) {
	installRouteResponseHandlers(t)
	cfg, _, _ := loadFileBudgetConfig(t, "compose")
	client := new(uploadSizeClient)
	router := compiledFileBudgetRouter(t, cfg, client)
	post := func(path, contentType string, body io.Reader, wantSize int) {
		t.Helper()
		client.calls, client.size = 0, 0
		req := httptest.NewRequest(http.MethodPost, "/v1/sys/file/"+path, body)
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if wantSize == 0 {
			assertJSONEnvelope(t, rec, xerr.REQUEST_PARAM_ERROR)
			if client.calls != 0 {
				t.Fatalf("%s 无效请求不应发起 RPC", path)
			}
			return
		}
		assertBudgetSuccess(t, rec)
		if client.calls != 1 || client.size != wantSize {
			t.Fatalf("%s 上传次数 %d，收到 %d 字节，预期 %d", path, client.calls, client.size, wantSize)
		}
	}

	const maxFile = 10 << 20
	data := make([]byte, maxFile+1)
	for _, size := range []int{maxFile, maxFile + 1} {
		want := maxFile
		if size > maxFile {
			want = 0
		}
		// 两种文件的 Base64 长度相同，必须按解码后大小判定。
		body := `{"name":"size.bin","content_base64":"` + base64.StdEncoding.EncodeToString(data[:size]) + `"}`
		post("upload", "application/json; charset=utf-8", strings.NewReader(body), want)
		if want != 0 && (client.scene != "common" || client.visibility != "private") {
			t.Fatal("JSON 上传丢失了 .api 声明的默认值")
		}
		var form bytes.Buffer
		writer := multipart.NewWriter(&form)
		part, err := writer.CreateFormFile("file", "size.bin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(data[:size]); err != nil {
			t.Fatal(err)
		}
		if err = writer.Close(); err != nil {
			t.Fatal(err)
		}
		post("upload-multipart", writer.FormDataContentType(), &form, want)
	}

	// MultiReader 没有已知长度，模拟分块传输。合法内容后的超量数据也须被拒绝。
	post("upload", "application/json", io.MultiReader(strings.NewReader(uploadBudgetBody)), 5)
	post("upload", "text/plain", strings.NewReader(uploadBudgetBody), 0)
	post("upload", "application/json", strings.NewReader(uploadBudgetBody+"{"), 0)
	post("upload", "application/json", strings.NewReader(`{"name":"incomplete"`), 0)
	post("upload", "application/json", strings.NewReader(`{"content_base64":"aGVsbG8="}`), 0)
	post("upload", "application/json", strings.NewReader(strings.Replace(uploadBudgetBody, "doc", "bad", 1)), 0)
	padding := strings.Repeat(" ", 14<<20)
	post("upload", "application/json", io.MultiReader(strings.NewReader(uploadBudgetBody), strings.NewReader(padding[len(uploadBudgetBody):])), 5)
	post("upload", "application/json", io.MultiReader(strings.NewReader(uploadBudgetBody), strings.NewReader(padding)), 0)
	const form = "--test\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n\r\na\r\n--test--\r\n"
	const multipartType = "multipart/form-data; boundary=test"
	post("upload-multipart", multipartType, io.MultiReader(strings.NewReader(form), strings.NewReader(padding[len(form):])), 1)
	post("upload-multipart", multipartType, io.MultiReader(strings.NewReader(form), strings.NewReader(padding)), 0)
}

type uploadSizeClient struct {
	fileservice.FileService
	grpc.ClientStream
	calls, size       int
	scene, visibility string
}

func (c *uploadSizeClient) UploadFile(_ context.Context, req *filepb.UploadFileRequest, _ ...grpc.CallOption) (*filepb.UploadFileResponse, error) {
	c.calls++
	c.size, c.scene, c.visibility = len(req.Content), req.Scene, req.Visibility
	return &filepb.UploadFileResponse{File: &filepb.FileInfo{Id: 1}}, nil
}

func (c *uploadSizeClient) UploadFileStream(context.Context, ...grpc.CallOption) (filepb.FileService_UploadFileStreamClient, error) {
	c.calls++
	return c, nil
}

func (c *uploadSizeClient) Send(chunk *filepb.UploadFileChunk) error {
	c.size += len(chunk.Content)
	return nil
}

func (c *uploadSizeClient) CloseAndRecv() (*filepb.UploadFileResponse, error) {
	return &filepb.UploadFileResponse{File: &filepb.FileInfo{Id: 1}}, nil
}

func TestFileUploadBudgetCoversStorageWithoutExtendingList(t *testing.T) {
	installRouteResponseHandlers(t)
	for _, mode := range []string{"host", "compose"} {
		t.Run(mode, func(t *testing.T) {
			apiConfig, rpcConfig, storageSeconds := loadFileBudgetConfig(t, mode)
			if rpcConfig.Timeout <= storageSeconds*1000 {
				t.Errorf("文件RPC服务端预算 %dms 必须覆盖存储 %ds", rpcConfig.Timeout, storageSeconds)
			}
			if apiConfig.FileRpc.Timeout <= rpcConfig.Timeout {
				t.Errorf("文件RPC客户端预算 %dms 必须覆盖服务端 %dms", apiConfig.FileRpc.Timeout, rpcConfig.Timeout)
			}
			client := &budgetFileClient{check: func(ctx context.Context, upload bool) {
				deadline, ok := ctx.Deadline()
				if !ok {
					t.Error("文件路由缺少请求截止时间")
					return
				}
				remaining := time.Until(deadline)
				if upload && remaining <= time.Duration(apiConfig.FileRpc.Timeout)*time.Millisecond {
					t.Errorf("上传HTTP剩余预算 %v 未覆盖文件RPC %dms", remaining, apiConfig.FileRpc.Timeout)
				}
				if !upload && (remaining > 3*time.Second || remaining < time.Second) {
					t.Errorf("文件列表应保留短请求预算，实际 %v", remaining)
				}
			}}
			router := compiledFileBudgetRouter(t, apiConfig, client)
			for _, endpoint := range []struct{ method, path, body string }{
				{http.MethodPost, "/v1/sys/file/upload", uploadBudgetBody},
				{http.MethodGet, "/v1/sys/file/list", ""},
			} {
				r := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(endpoint.body))
				r.Header.Set("Content-Type", "application/json")
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, r)
				assertBudgetSuccess(t, recorder)
			}
		})
	}
}

func TestFileUploadConfiguredClientAllowsSlowRPCAndPropagatesCancellation(t *testing.T) {
	installRouteResponseHandlers(t)
	apiConfig, _, _ := loadFileBudgetConfig(t, "compose")
	for _, test := range []struct {
		name   string
		delay  time.Duration
		cancel bool
	}{
		{name: "超过旧2秒预算仍成功", delay: 2200 * time.Millisecond},
		{name: "调用方取消传递到慢RPC", delay: time.Minute, cancel: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			server := grpc.NewServer()
			stub := &slowFileBudgetServer{delay: test.delay, canceled: make(chan struct{})}
			filepb.RegisterFileServiceServer(server, stub)
			go func() { _ = server.Serve(listener) }()
			t.Cleanup(func() { server.Stop(); _ = listener.Close() })
			t.Logf("慢文件RPC桩 %s，测试结束精确关闭", listener.Addr())
			clientConfig := *apiConfig.FileRpc
			clientConfig.Endpoints = []string{listener.Addr().String()}
			clientConfig.Middlewares.Duration = false
			client, err := zrpc.NewClient(clientConfig)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = client.Conn().Close() })
			router := compiledFileBudgetRouter(t, apiConfig, fileservice.NewFileService(client))
			r := httptest.NewRequest(http.MethodPost, "/v1/sys/file/upload", strings.NewReader(uploadBudgetBody))
			r.Header.Set("Content-Type", "application/json")
			if test.cancel {
				ctx, cancel := context.WithTimeout(r.Context(), 100*time.Millisecond)
				defer cancel()
				r = r.WithContext(ctx)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, r)
			if !test.cancel {
				assertBudgetSuccess(t, recorder)
				return
			}
			select {
			case <-stub.canceled:
			case <-time.After(2 * time.Second):
				t.Fatal("调用方取消没有传递到RPC，后台调用仍占用资源")
			}
			var body struct {
				Code int `json:"code"`
			}
			if json.Unmarshal(recorder.Body.Bytes(), &body) == nil && body.Code == 200 {
				t.Fatal("取消的上传不能报告成功")
			}
		})
	}
}

func loadFileBudgetConfig(t *testing.T, mode string) (config.Config, zrpc.RpcServerConf, int64) {
	t.Helper()
	root := filepath.Join("..", "..", "..", "..", "..")
	apiPath, filePath := "application/admin/api/etc/admin.yaml", "application/file/rpc/etc/file.yaml"
	if mode == "compose" {
		apiPath, filePath = "docker/etc/admin-api.yaml", "docker/etc/file-rpc.yaml"
	}
	var apiConfig config.Config
	if err := conf.Load(filepath.Join(root, apiPath), &apiConfig, conf.UseEnv()); err != nil {
		t.Fatal(err)
	}
	var fileConfig struct {
		zrpc.RpcServerConf
		Storage struct{ RequestTimeoutSeconds int64 }
	}
	if err := conf.Load(filepath.Join(root, filePath), &fileConfig, conf.UseEnv()); err != nil {
		t.Fatal(err)
	}
	return apiConfig, fileConfig.RpcServerConf, fileConfig.Storage.RequestTimeoutSeconds
}

// 使用框架公开启动选项取得已完成路由绑定的 handler，并在监听前停止启动。
// 随后仅用 httptest 调用真实中间件链，不启动项目服务或访问数据库。
func compiledFileBudgetRouter(t *testing.T, c config.Config, client fileservice.FileService) http.Handler {
	t.Helper()
	c.Name, c.Mode, c.Log.Mode = "file-upload-budget-test", "test", "console"
	c.DevServer.Enabled, c.Middlewares.Log = false, false
	server, err := rest.NewServer(c.RestConf)
	if err != nil {
		t.Fatal(err)
	}
	RegisterHandlers(server, &svc.ServiceContext{Config: c, FileRpc: client, Validator: svc.NewValidator()})
	server.Use(func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), middleware.CtxKeyUserID, int64(7))
			next(w, r.WithContext(ctx))
		}
	})
	type stopBeforeListen struct{}
	var router http.Handler
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				if _, ok := recovered.(stopBeforeListen); !ok {
					panic(recovered)
				}
			}
		}()
		server.StartWithOpts(func(httpServer *http.Server) {
			router = httpServer.Handler
			panic(stopBeforeListen{})
		})
	}()
	if router == nil {
		t.Fatal("未取得实际注册路由")
	}
	return router
}

func assertBudgetSuccess(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	var body struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil || recorder.Code != http.StatusOK || body.Code != 200 {
		t.Fatalf("文件请求没有成功：HTTP=%d，body=%s，err=%v", recorder.Code, recorder.Body.String(), err)
	}
}

type budgetFileClient struct {
	fileservice.FileService
	check func(context.Context, bool)
}

func (c *budgetFileClient) UploadFile(ctx context.Context, _ *filepb.UploadFileRequest, _ ...grpc.CallOption) (*filepb.UploadFileResponse, error) {
	c.check(ctx, true)
	return &filepb.UploadFileResponse{File: &filepb.FileInfo{Id: 1, OriginalName: "budget.txt"}}, nil
}

func (c *budgetFileClient) GetFileList(ctx context.Context, _ *filepb.GetFileListRequest, _ ...grpc.CallOption) (*filepb.GetFileListResponse, error) {
	c.check(ctx, false)
	return &filepb.GetFileListResponse{Page: &filepb.PageResponse{}}, nil
}

type slowFileBudgetServer struct {
	filepb.UnimplementedFileServiceServer
	delay    time.Duration
	canceled chan struct{}
}

func (s *slowFileBudgetServer) UploadFile(ctx context.Context, _ *filepb.UploadFileRequest) (*filepb.UploadFileResponse, error) {
	select {
	case <-time.After(s.delay):
		return &filepb.UploadFileResponse{File: &filepb.FileInfo{Id: 1, OriginalName: "budget.txt"}}, nil
	case <-ctx.Done():
		close(s.canceled)
		return nil, ctx.Err()
	}
}
