package tenantservicelogic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"go-zero-admin/application/tenant/rpc/internal/model"
	"go-zero-admin/pkg/objectstorage"
)

func TestDeleteTenantBucketsRejectsReusedSlug(t *testing.T) {
	old := &model.TenantRegistry{Id: 7, InstanceId: uuid.NewString(), ComposeProject: "gozero-t-demo"}
	for _, tc := range []struct {
		name, instance string
		allow          bool
	}{
		{"同一登记的新实例", uuid.NewString(), false},
		{"缺少新实例标签", "", false},
		{"原实例", old.InstanceId, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lists, deletes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Query().Has("tagging"):
					instanceTag := ""
					if tc.instance != "" {
						instanceTag = "<Tag><Key>TenantInstanceId</Key><Value>" + tc.instance + "</Value></Tag>"
					}
					fmt.Fprintf(w, "<Tagging><TagSet><Tag><Key>TenantProject</Key><Value>gozero-t-demo</Value></Tag><Tag><Key>TenantRegistryId</Key><Value>7</Value></Tag>%s</TagSet></Tagging>", instanceTag)
				case r.Method == http.MethodGet && r.URL.Query().Has("list-type"):
					lists.Add(1)
					fmt.Fprint(w, "<ListBucketResult/>")
				case r.Method == http.MethodDelete:
					deletes.Add(1)
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("意外的存储操作 %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusForbidden)
				}
			}))
			defer server.Close()
			config := objectstorage.Config{Endpoint: server.URL, Region: "us-east-1", AccessKeyID: "fixture", SecretAccessKey: "fixture", PublicBucket: "demo-public", PrivateBucket: "demo-private"}
			err := deleteTenantBuckets(t.Context(), config, old)
			var want int32
			if tc.allow {
				want = 2
			}
			if (err == nil) != tc.allow || lists.Load() != want || deletes.Load() != want {
				t.Fatalf("列举 %d 次，删除 %d 次，结果 %v", lists.Load(), deletes.Load(), err)
			}
		})
	}
}

func TestTenantBucketTagCancellation(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		createStatus, deleteStatus int
		deletes                    int32
		cleanupFailed              bool
	}{
		{"取消后仍回收空桶", 200, 204, 1, false},
		{"桶已不存在", 200, 404, 1, false},
		{"非空桶拒绝回收", 200, 409, 1, true},
		{"创建未确认不补偿", 409, 204, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var deletes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodHead:
					w.WriteHeader(http.StatusNotFound)
				case r.Method == http.MethodPut && r.URL.Path == "/demo-public" && r.URL.Query().Has("tagging"):
					cancel()
					w.WriteHeader(http.StatusForbidden)
				case r.Method == http.MethodPut && r.URL.Path == "/demo-public":
					w.WriteHeader(tc.createStatus)
				case r.Method == http.MethodDelete && r.URL.Path == "/demo-public":
					deletes.Add(1)
					w.WriteHeader(tc.deleteStatus)
				default:
					t.Errorf("意外的存储操作 %s %s", r.Method, r.URL.Path)
					w.WriteHeader(http.StatusForbidden)
				}
			}))
			defer server.Close()
			config := objectstorage.Config{Endpoint: server.URL, Region: "us-east-1", AccessKeyID: "fixture", SecretAccessKey: "fixture", PublicBucket: "demo-public", PrivateBucket: "demo-private"}
			err := createTenantBuckets(ctx, config, &model.TenantRegistry{Id: 7, InstanceId: uuid.NewString(), ComposeProject: "gozero-t-demo"})
			if err == nil || errors.Is(err, errBucketCleanup) != tc.cleanupFailed || deletes.Load() != tc.deletes {
				t.Fatalf("回收次数 %d，结果 %v", deletes.Load(), err)
			}
			if tc.deletes > 0 && !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatal("未触发标记时取消")
			}
		})
	}
}
