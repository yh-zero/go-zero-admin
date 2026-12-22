package model

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
)

func TestCountGroupReadsAfterEnqueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var counts, other countGroup
		first := make(chan struct{})
		var calls int
		read := func(ctx context.Context) (int64, error) {
			calls++
			if calls == 1 {
				<-first
				return 10, nil
			}
			return 11, ctx.Err()
		}
		check := func(want int64) {
			n, err := counts.read(t.Context(), read)
			if n != want || err != nil {
				t.Errorf("总数 %d，预期 %d，错误 %v", n, want, err)
			}
		}
		go check(10)
		synctest.Wait()
		// 模拟首批读到 10 后已提交新用户，后到的请求不能复用原查询。
		for range 32 {
			go check(11)
		}
		synctest.Wait()
		if calls != 1 {
			t.Fatalf("同一实例出现并行全表统计，已发起 %d 次", calls)
		}
		if n, err := other.read(t.Context(), func(context.Context) (int64, error) { return 3, nil }); n != 3 || err != nil {
			t.Fatal("不同模型实例共享了统计")
		}
		close(first)
		synctest.Wait()
		if calls != 2 {
			t.Fatalf("33 个重叠请求应只发起两次统计，实际 %d", calls)
		}
		check(11)
		if calls != 3 {
			t.Fatal("串行请求复用了旧总数")
		}
	})
}

func TestCountGroupCancellationAndFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var counts countGroup
		first, cancelFirst := context.WithCancel(t.Context())
		waiter, cancelWaiter := context.WithCancel(t.Context())
		var started, stopped int
		block := func(ctx context.Context) (int64, error) {
			started++
			<-ctx.Done()
			stopped++
			return 0, ctx.Err()
		}
		expectCancel := func(ctx context.Context) {
			if _, err := counts.read(ctx, block); !errors.Is(err, context.Canceled) {
				t.Errorf("未保留取消语义 %v", err)
			}
		}
		go expectCancel(first)
		synctest.Wait()
		go expectCancel(waiter)
		synctest.Wait()
		cancelWaiter()
		synctest.Wait()
		cancelFirst()
		synctest.Wait()
		if started != 1 || stopped != 1 {
			t.Fatalf("无人等待仍执行查询，启动 %d 结束 %d", started, stopped)
		}

		release := make(chan struct{})
		hold := func(context.Context) (int64, error) { <-release; return 1, nil }
		go counts.read(t.Context(), hold)
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		finish := make(chan struct{})
		failure := errors.New("数据库故障")
		query := func(ctx context.Context) (int64, error) {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-finish:
				return 0, failure
			}
		}
		go func() {
			if _, err := counts.read(ctx, query); !errors.Is(err, context.Canceled) {
				t.Errorf("等待取消未返回 %v", err)
			}
		}()
		synctest.Wait()
		healthy := make(chan error, 1)
		go func() { _, err := counts.read(t.Context(), query); healthy <- err }()
		synctest.Wait()
		close(release)
		synctest.Wait()
		cancel()
		synctest.Wait()
		if len(healthy) != 0 {
			t.Fatal("单个请求取消中断了同批其他请求")
		}
		close(finish)
		if err := <-healthy; !errors.Is(err, failure) {
			t.Fatalf("计数错误未传递 %v", err)
		}
		if n, err := counts.read(t.Context(), hold); n != 1 || err != nil {
			t.Fatal("后续请求未恢复")
		}
	})
}

func TestUserCountScopeAndFilters(t *testing.T) {
	for _, tc := range []struct {
		scope  string
		filter UserListFilter
		all    bool
	}{
		{"ALL", UserListFilter{}, true},
		{"SELF", UserListFilter{}, false},
		{"DEPT", UserListFilter{}, false}, // 部门为 0 时没有占位符，也不能共用全量计数。
		{"DEPT_AND_CHILDREN", UserListFilter{}, false},
		{"ALL", UserListFilter{Username: "a"}, false},
		{"ALL", UserListFilter{Nickname: "b"}, false},
		{"ALL", UserListFilter{DeptId: 2}, false},
		{"ALL", UserListFilter{Status: 1}, false},
	} {
		tc.filter.Actor.UserId = 1
		query := func(_ context.Context, v any, _ string, _ ...any) error {
			*v.(*[]UserRoleScope) = []UserRoleScope{{
				Code: "reader", DataScope: tc.scope, DepartmentPath: "/1/",
				PolicyPath: "/v1/sys/user/list", PolicyMethod: "GET",
			}}
			return nil
		}
		where, _, err := userListWhere(t.Context(), query, tc.filter)
		if err != nil || (where == allUsersWhere) != tc.all {
			t.Fatalf("条件 %+v 生成 %q，错误 %v", tc, where, err)
		}
	}
}

func TestExactPageTotal(t *testing.T) {
	_, db := permissionTestDB(t)
	conn := &accessReadCounter{SqlConn: db}
	cache := sqlc.NewConnWithCache(conn, permissionTestCache{})
	type item struct {
		ID int64 `db:"id"`
	}
	const from = " FROM (SELECT 1 id UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4) data WHERE id<=?"
	for _, tc := range []struct {
		page, size, maxID int64
		rows, queries     int
	}{
		{1, 2, 0, 0, 1}, {0, 0, 3, 3, 1}, {1, 2, 3, 2, 2},
		{2, 2, 4, 2, 2}, {2, 2, 3, 1, 1}, {3, 2, 3, 0, 2},
		// 页码合法但偏移量超出 int64，不能回绕到首页或把负数传给数据库。
		{1<<60 + 1, 16, 4, 0, 1}, {1<<59 + 1, 16, 4, 0, 1},
	} {
		conn.queries = 0
		rows, total, err := listPageByID[item](t.Context(), cache, "id", from, []any{tc.maxID}, tc.page, tc.size, nil)
		if err != nil || total != tc.maxID || len(rows) != tc.rows || conn.queries != tc.queries {
			t.Fatalf("分页 %+v，返回 %d/%d，查询 %d 次，错误 %v", tc, len(rows), total, conn.queries, err)
		}
		for i, r := range rows {
			if r.ID != tc.maxID-(tc.page-1)*tc.size-int64(i) {
				t.Fatal("降序或偏移量不符")
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := listPageByID[item](ctx, cache, "id", from, []any{1}, 1, 2, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("请求取消不能被当成空页")
	}
}

func TestDepartmentClauseMatchesOriginal(t *testing.T) {
	db, _ := permissionTestDB(t)
	for _, id := range []int64{0, 1, 2} {
		scope := userDataScope{actor: UserActor{UserId: 9, DeptId: id}, department: true, self: true}
		where, args := scope.clause()
		var mismatch int
		err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM (
 SELECT 1 id,NULL dept_id UNION ALL SELECT 2,0 UNION ALL SELECT 3,1 UNION ALL SELECT 9,2
) sample WHERE ((`+where+`) IS TRUE) <> ((id=9 OR COALESCE(dept_id,0)=?) IS TRUE)`, append(args, id)...).Scan(&mismatch)
		if err != nil || mismatch != 0 {
			t.Fatalf("部门 %d 与原授权不符: %d, %v", id, mismatch, err)
		}
	}
}
