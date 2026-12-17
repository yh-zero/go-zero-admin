package svc

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/zrpc"
	"go-zero-admin/application/admin/rpc/internal/config"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/file/rpc/client/fileservice"
	"go-zero-admin/application/file/rpc/filepb"
	"go-zero-admin/pkg/casbinauth"
	"go-zero-admin/pkg/exportcsv"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/worker"
)

type ServiceContext struct {
	Config   config.Config
	DB       sqlx.SqlConn
	Redis    *redis.Redis
	Sessions *jwtx.SessionStore
	FileRpc  fileservice.FileService

	SysUserModel        model.SysUserModel
	SysDeptModel        model.SysDeptModel
	SysRoleModel        model.SysRoleModel
	SysMenuModel        model.SysMenuModel
	SysRoleMenuModel    model.SysRoleMenuModel
	SysApiModel         model.SysApiModel
	SysPermissionModel  model.SysPermissionModel
	CasbinRuleModel     model.CasbinRuleModel
	SysDictModel        model.SysDictModel
	SysAuditLogModel    model.SysAuditLogModel
	SecurityEvents      *worker.AuditQueue[model.SysAuditLog]
	SysPolicyStateModel model.SysPolicyStateModel
	NotificationModel   model.NotificationModel
	ExportTaskModel     model.ExportTaskModel
	ExportWorker        *worker.Pool
	Enforcer            *casbinauth.Holder
	policyState         atomic.Pointer[policySnapshotData]
	policyRefresh       sync.Mutex
}

type policySnapshotData struct {
	revision, generatedAt int64
	rules                 []casbinauth.PolicyRule
}

func configureMysqlPool(conn sqlx.SqlConn, maxOpen, maxIdle int) error {
	// 两项均为零时保留 go-zero 默认值和首次查询时才建连的行为。
	if maxOpen == 0 && maxIdle == 0 {
		return nil
	}
	if maxOpen <= 0 || maxIdle < 0 || maxIdle > maxOpen {
		return errors.New("Mysql.MaxOpenConns 必须为正数，MaxIdleConns 必须在 0 和 MaxOpenConns 之间")
	}
	db, err := conn.RawDB()
	if err != nil {
		return errors.New("初始化 MySQL 连接池失败")
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	return nil
}

func NewServiceContext(c config.Config) *ServiceContext {
	// 超出导出上限仍回滚只读事务，但不计入共享数据库连接的熔断失败数。
	conn := sqlx.NewMysql(c.Mysql.DataSource, sqlx.WithAcceptable(exportcsv.IsLimitError))
	if err := configureMysqlPool(conn, c.Mysql.MaxOpenConns, c.Mysql.MaxIdleConns); err != nil {
		panic(err)
	}
	rdb := redis.MustNewRedis(c.CacheRedis[0].RedisConf)
	sessionRedis := jwtx.NewSessionRedisWithMaxIdleConns(c.CacheRedis[0].RedisConf, c.SessionRedisMaxIdleConns)
	ctx := &ServiceContext{
		Config:              c,
		DB:                  conn,
		Redis:               rdb,
		Sessions:            jwtx.NewSessionStore(sessionRedis, "admin"),
		SysUserModel:        model.NewSysUserModel(conn, c.CacheRedis),
		SysDeptModel:        model.NewSysDeptModel(conn, c.CacheRedis),
		SysRoleModel:        model.NewSysRoleModel(conn, c.CacheRedis),
		SysMenuModel:        model.NewSysMenuModel(conn, c.CacheRedis),
		SysRoleMenuModel:    model.NewSysRoleMenuModel(conn, c.CacheRedis),
		SysApiModel:         model.NewSysApiModel(conn, c.CacheRedis),
		SysPermissionModel:  model.NewSysPermissionModel(conn, c.CacheRedis),
		CasbinRuleModel:     model.NewCasbinRuleModel(conn, c.CacheRedis),
		SysDictModel:        model.NewSysDictModel(conn, c.CacheRedis),
		SysAuditLogModel:    model.NewSysAuditLogModel(conn, c.CacheRedis),
		SysPolicyStateModel: model.NewSysPolicyStateModel(conn, c.CacheRedis),
		NotificationModel:   model.NewNotificationModel(conn),
		ExportTaskModel:     model.NewExportTaskModel(conn, c.Export.RetentionDays),
	}
	if c.FileRpc != nil && !c.DisableFileService {
		fileService := filepb.File_application_file_rpc_desc_file_proto.Services().Get(0)
		for i := 0; i < fileService.Methods().Len(); i++ {
			zrpc.DontLogClientContentForMethod("/" + string(fileService.FullName()) + "/" + string(fileService.Methods().Get(i).Name()))
		}
		ctx.FileRpc = fileservice.NewFileService(zrpc.MustNewClient(*c.FileRpc))
	}
	enforcer, err := casbinauth.NewHolder(nil)
	if err != nil {
		panic("create casbin enforcer failed: " + err.Error())
	}
	ctx.Enforcer = enforcer
	if err := ctx.refreshPolicies(context.Background()); err != nil {
		panic("load casbin policies failed: " + err.Error())
	}
	go casbinauth.WatchChanges(sessionRedis, ctx.refreshPolicies)
	return ctx
}

func (s *ServiceContext) refreshPolicies(ctx context.Context) error {
	s.policyRefresh.Lock()
	defer s.policyRefresh.Unlock()
	revision, err := s.SysPolicyStateModel.CurrentRevision(ctx)
	if err != nil {
		return err
	}
	if revision <= 0 {
		return errors.New("权限策略版本无效")
	}
	current := s.policyState.Load()
	if current != nil && current.revision >= revision {
		return nil
	}
	revision, rules, err := s.CasbinRuleModel.ReadPolicySnapshot(ctx)
	if err != nil {
		return err
	}
	if revision <= 0 {
		return errors.New("权限策略快照缺少有效版本")
	}
	if current != nil && current.revision >= revision {
		return nil
	}
	if err = s.Enforcer.Swap(rules); err != nil {
		return err
	}
	s.policyState.Store(&policySnapshotData{revision: revision, generatedAt: time.Now().Unix(), rules: rules})
	return nil
}

// 返回的规则切片只读，版本、时间和规则属于同一次成功装载。
func (s *ServiceContext) Policies(ctx context.Context) ([]casbinauth.PolicyRule, int64, int64, error) {
	if err := s.refreshPolicies(ctx); err != nil {
		return nil, 0, 0, err
	}
	state := s.policyState.Load()
	return state.rules, state.revision, state.generatedAt, nil
}

func (s *ServiceContext) PolicySnapshot() (revision, generatedAt int64) {
	state := s.policyState.Load()
	if state == nil {
		return 0, 0
	}
	return state.revision, state.generatedAt
}

// 权限变更事务已递增版本。即使请求已取消或本节点刷新失败，也通知其他实例重新对账。
func (s *ServiceContext) PublishPolicyChanged(ctx context.Context) {
	detached := context.WithoutCancel(ctx)
	refreshCtx, cancel := context.WithTimeout(detached, 10*time.Second)
	if err := s.refreshPolicies(refreshCtx); err != nil {
		logx.WithContext(detached).Errorf("刷新权限策略失败: %v", err)
	}
	cancel()
	notifyCtx, cancel := context.WithTimeout(detached, time.Second)
	defer cancel()
	if _, err := s.Redis.PublishCtx(notifyCtx, casbinauth.PolicySyncChannel, "changed"); err != nil {
		logx.WithContext(detached).Errorf("发布权限策略变更失败: %v", err)
	}
}
