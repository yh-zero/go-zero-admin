package dept

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/deptservice"

	"github.com/go-playground/validator/v10"
	"google.golang.org/grpc"
)

type myDeptRPC struct {
	deptservice.DeptService
	compact bool
	row     *adminpb.DeptInfo
}

func (r *myDeptRPC) GetMyDepts(_ context.Context, in *adminpb.GetMyDeptsRequest, _ ...grpc.CallOption) (*adminpb.GetMyDeptsResponse, error) {
	r.compact = in.Compact
	return &adminpb.GetMyDeptsResponse{List: []*adminpb.DeptInfo{r.row}}, nil
}

func TestMyDeptProjection(t *testing.T) {
	rpc := &myDeptRPC{row: &adminpb.DeptInfo{Id: 2, Name: "研发", Leader: "负责人", MemberCount: 3}}
	logic := NewGetMyDeptsLogic(t.Context(), &svc.ServiceContext{Validator: validator.New(), DeptRpc: rpc})
	for _, compact := range []bool{false, true} {
		got, err := logic.GetMyDepts(&types.GetMyDeptsReq{Compact: compact})
		if err != nil || rpc.compact != compact || len(got.List) != 1 {
			t.Fatalf("部门选项请求不符，compact=%v，err=%v", compact, err)
		}
		var want any = mapDeptInfo(rpc.row)
		if compact {
			want = map[string]any{"id": 2, "name": "研发"}
		}
		fields := func(v any) map[string]any {
			t.Helper()
			body, err := json.Marshal(v)
			var data map[string]any
			if err != nil || json.Unmarshal(body, &data) != nil {
				t.Fatal("部门字段序列化失败")
			}
			return data
		}
		if !reflect.DeepEqual(fields(got.List[0]), fields(want)) {
			t.Fatalf("部门字段与契约不符，compact=%v", compact)
		}
	}
}
