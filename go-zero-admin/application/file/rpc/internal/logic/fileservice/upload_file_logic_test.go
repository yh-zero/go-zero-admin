package fileservicelogic

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"go-zero-admin/application/file/rpc/filepb"
	"go-zero-admin/application/file/rpc/internal/model"
	"go-zero-admin/application/file/rpc/internal/svc"
	"go-zero-admin/pkg/objectstorage"
)

type uploadFiles struct {
	model.SysFileModel
	registered               atomic.Bool
	failRegister, failCommit bool
	file                     *model.SysFile
	commits, confirmations   int
}

func (m *uploadFiles) RegisterUpload(_ context.Context, file *model.SysFile) (int64, error) {
	if m.failRegister {
		return 0, errors.New("登记失败")
	}
	m.file = file
	m.registered.Store(true)
	return 11, nil
}

func (m *uploadFiles) CommitUpload(_ context.Context, id int64, file *model.SysFile) (int64, error) {
	m.commits++
	if id != 11 || file.ObjectKey != m.file.ObjectKey || m.failCommit {
		return 0, errors.New("未收到提交回执")
	}
	return 12, nil
}

func (m *uploadFiles) CheckUploadCleanup(context.Context, *model.SysFileUploadIntent) (bool, error) {
	return true, nil
}

func (m *uploadFiles) ClaimUploadCleanup(context.Context) (*model.SysFileUploadIntent, error) {
	return &model.SysFileUploadIntent{Id: 11, Bucket: "old-bucket", ObjectKey: "doc/sample.txt", Attempts: 2}, nil
}

func (m *uploadFiles) ConfirmUploadCleanup(context.Context, *model.SysFileUploadIntent) error {
	m.confirmations++
	return nil
}

func uploadService(t *testing.T, files *uploadFiles, handle http.HandlerFunc) *svc.ServiceContext {
	t.Helper()
	server := httptest.NewServer(handle)
	t.Cleanup(server.Close)
	s := &svc.ServiceContext{SysFileModel: files}
	s.Config.Storage = objectstorage.Config{
		Endpoint: server.URL, ExternalEndpoint: server.URL, Region: "us-east-1",
		AccessKeyID: "test", SecretAccessKey: "test", PublicBucket: "public-test", PrivateBucket: "private-test",
	}
	store, err := objectstorage.New(s.Config.Storage)
	if err != nil {
		t.Fatal(err)
	}
	s.Store = store
	return s
}

func TestUploadRequiresIntentAndNeverDeletesOnUncertainResult(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		failRegister, failPut, failCommit bool
		puts, commits                     int
	}{
		{"登记失败", true, false, false, 0, 0},
		{"存储失败", false, true, false, 1, 0},
		{"提交未知", false, false, true, 1, 1},
		{"发布成功", false, false, false, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := &uploadFiles{failRegister: tc.failRegister, failCommit: tc.failCommit}
			var puts atomic.Int32
			service := uploadService(t, files, func(w http.ResponseWriter, r *http.Request) {
				if !files.registered.Load() || r.Method != http.MethodPut || r.URL.Path != "/private-test/"+files.file.ObjectKey {
					t.Errorf("未登记或预期外的存储请求 %s", r.Method)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				puts.Add(1)
				if tc.failPut {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusOK)
			})
			resp, err := NewUploadFileLogic(t.Context(), service).UploadFile(&filepb.UploadFileRequest{
				Actor: &filepb.Actor{UserID: 7}, OriginalName: "test.txt", Content: []byte("sample"),
			})
			if int(puts.Load()) != tc.puts || files.commits != tc.commits {
				t.Fatalf("写入 %d 提交 %d", puts.Load(), files.commits)
			}
			if tc.failRegister || tc.failPut || tc.failCommit {
				if err == nil || resp != nil {
					t.Fatal("失败或未知不得返回成功")
				}
				return
			}
			if err != nil || resp.File.Id != 12 || !strings.HasPrefix(resp.File.ObjectKey, "common/") || resp.File.Bucket != "private-test" {
				t.Fatalf("发布结果异常 %v", err)
			}
		})
	}
}

func TestUploadCanceledWithPutInFlight(t *testing.T) {
	files := &uploadFiles{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	var puts atomic.Int32
	service := uploadService(t, files, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || !files.registered.Load() {
			t.Errorf("预期仅在登记后执行 PUT，收到 %s", r.Method)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		puts.Add(1)
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
		}
		// 存储已接受写入，但客户端在收到回执之前取消。
		cancel()
		<-release
	})
	resp, err := NewUploadFileLogic(ctx, service).UploadFile(&filepb.UploadFileRequest{
		Actor: &filepb.Actor{UserID: 7}, OriginalName: "test.txt", Content: []byte("sample"),
	})
	if err == nil || resp != nil || puts.Load() != 1 || files.commits != 0 || files.confirmations != 0 {
		t.Fatal("取消后不能发布、重发或直接清除登记")
	}
}

func TestUploadCleanupConfirmsOnlySuccessfulDelete(t *testing.T) {
	files := &uploadFiles{}
	var calls atomic.Int32
	service := uploadService(t, files, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/old-bucket/doc/sample.txt" {
			t.Error("应按登记的原始桶和键清理")
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if service.RunUploadCleanup(t.Context()) || files.confirmations != 0 {
		t.Fatal("删除失败应暂缓重试，保留登记")
	}
	if !service.RunUploadCleanup(t.Context()) || files.confirmations != 1 || calls.Load() != 2 {
		t.Fatal("重试应删除并写回执")
	}
}
