package svc

import (
	"context"
	"crypto/tls"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-playground/validator/v10"
	goredis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"

	"go-zero-admin/application/admin/api/internal/config"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	apiserviceclient "go-zero-admin/application/admin/rpc/client/apiservice"
	auditserviceclient "go-zero-admin/application/admin/rpc/client/auditservice"
	authserviceclient "go-zero-admin/application/admin/rpc/client/authservice"
	casbinserviceclient "go-zero-admin/application/admin/rpc/client/casbinservice"
	deptserviceclient "go-zero-admin/application/admin/rpc/client/deptservice"
	dictserviceclient "go-zero-admin/application/admin/rpc/client/dictservice"
	exportserviceclient "go-zero-admin/application/admin/rpc/client/exportservice"
	healthserviceclient "go-zero-admin/application/admin/rpc/client/healthservice"
	menuserviceclient "go-zero-admin/application/admin/rpc/client/menuservice"
	notificationserviceclient "go-zero-admin/application/admin/rpc/client/notificationservice"
	profileserviceclient "go-zero-admin/application/admin/rpc/client/profileservice"
	roleserviceclient "go-zero-admin/application/admin/rpc/client/roleservice"
	userserviceclient "go-zero-admin/application/admin/rpc/client/userservice"
	"go-zero-admin/application/ai/rpc/aipb"
	aiserviceclient "go-zero-admin/application/ai/rpc/client/aiservice"
	"go-zero-admin/application/app/rpc/apppb"
	appadminserviceclient "go-zero-admin/application/app/rpc/client/appadminservice"
	appauthserviceclient "go-zero-admin/application/app/rpc/client/appauthservice"
	fileserviceclient "go-zero-admin/application/file/rpc/client/fileservice"
	"go-zero-admin/application/file/rpc/filepb"
	tenantserviceclient "go-zero-admin/application/tenant/rpc/client/tenantservice"
	"go-zero-admin/application/tenant/rpc/tenantpb"
	"go-zero-admin/pkg/casbinauth"
	"go-zero-admin/pkg/jwtx"
)

type ServiceContext struct {
	Config          config.Config
	AdminRpc        zrpc.Client
	FileRpcConn     zrpc.Client
	AuthRpc         authserviceclient.AuthService
	UserRpc         userserviceclient.UserService
	DeptRpc         deptserviceclient.DeptService
	RoleRpc         roleserviceclient.RoleService
	FileRpc         fileserviceclient.FileService
	CasbinRpc       casbinserviceclient.CasbinService
	NotificationRpc notificationserviceclient.NotificationService
	ExportRpc       exportserviceclient.ExportService
	MenuRpc         menuserviceclient.MenuService
	DictRpc         dictserviceclient.DictService
	ApiRpc          apiserviceclient.ApiService
	AuditRpc        auditserviceclient.AuditService
	ProfileRpc      profileserviceclient.ProfileService
	Redis           *goredis.Client
	Sessions        *jwtx.SessionStore
	HealthRpc       healthserviceclient.HealthService
	ApiRoutes       []*adminpb.ApiRoute
	policyState     atomic.Pointer[Policy]
	policyRefresh   sync.Mutex
	TenantRpc       tenantserviceclient.TenantService
	AppAuthRpc      appauthserviceclient.AppAuthService
	AppAdminRpc     appadminserviceclient.AppAdminService
	AiRpc           aiserviceclient.AiService
	// Validator 请求参数校验器：logic 入口调用 StructCtx，校验规则见 .api 类型的 validate 标签
	Validator *validator.Validate
}

// Policy 将版本与执行器一起发布，外部只能读取，不能替换已发布的规则。
type Policy struct {
	revision, generatedAt, loadedAt int64
	enforcer                        *casbinauth.Holder
}

func NewPolicy(resp *adminpb.ListPoliciesResponse) (*Policy, error) {
	if resp.GetRevision() <= 0 {
		return nil, errors.New("权限策略快照缺少有效版本")
	}
	rules := make([]casbinauth.PolicyRule, 0, len(resp.Rules))
	for _, r := range resp.Rules {
		rules = append(rules, casbinauth.PolicyRule{Ptype: r.GetPtype(), V0: r.GetV0(), V1: r.GetV1(), V2: r.GetV2(), V3: r.GetV3(), V4: r.GetV4(), V5: r.GetV5()})
	}
	enforcer, err := casbinauth.NewHolder(rules)
	if err != nil {
		return nil, err
	}
	return &Policy{revision: resp.Revision, generatedAt: resp.GeneratedAt, loadedAt: time.Now().Unix(), enforcer: enforcer}, nil
}

func (p *Policy) Enforce(sub, dom, obj, act string) (bool, error) {
	if p == nil || p.enforcer == nil {
		return false, errors.New("请求缺少策略快照")
	}
	return p.enforcer.Enforce(sub, dom, obj, act)
}

func (p *Policy) Explain(sub, dom, obj, act string) (bool, string, string, error) {
	if p == nil || p.enforcer == nil {
		return false, "", "", errors.New("请求缺少策略快照")
	}
	return p.enforcer.Explain(sub, dom, obj, act)
}

func NewServiceContext(c config.Config) *ServiceContext {
	ignoreRPCContent(adminpb.File_application_admin_rpc_desc_admin_proto)
	adminRpc := zrpc.MustNewClient(c.AdminRpc)

	redisOptions := &goredis.Options{Addr: c.Redis.Host, Username: c.Redis.User, Password: c.Redis.Pass}
	if c.Redis.Tls {
		redisOptions.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	rdb := goredis.NewClient(redisOptions)

	casbinSvc := casbinserviceclient.NewCasbinService(adminRpc)

	// 启动时拉全量策略
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resp, err := casbinSvc.ListPolicies(ctx, &adminpb.ListPoliciesRequest{})
	if err != nil {
		panic("load casbin policies failed: " + err.Error())
	}
	policy, err := NewPolicy(resp)
	if err != nil {
		panic("create enforcer failed: " + err.Error())
	}

	svcCtx := &ServiceContext{
		Config:          c,
		AdminRpc:        adminRpc,
		HealthRpc:       healthserviceclient.NewHealthService(adminRpc),
		Sessions:        jwtx.NewSessionStore(rdb, "admin"),
		AuthRpc:         authserviceclient.NewAuthService(adminRpc),
		UserRpc:         userserviceclient.NewUserService(adminRpc),
		DeptRpc:         deptserviceclient.NewDeptService(adminRpc),
		RoleRpc:         roleserviceclient.NewRoleService(adminRpc),
		CasbinRpc:       casbinSvc,
		NotificationRpc: notificationserviceclient.NewNotificationService(adminRpc),
		ExportRpc:       exportserviceclient.NewExportService(adminRpc),
		MenuRpc:         menuserviceclient.NewMenuService(adminRpc),
		DictRpc:         dictserviceclient.NewDictService(adminRpc),
		ApiRpc:          apiserviceclient.NewApiService(adminRpc),
		AuditRpc:        auditserviceclient.NewAuditService(adminRpc),
		ProfileRpc:      profileserviceclient.NewProfileService(adminRpc),
		Redis:           rdb,
		Validator:       NewValidator(),
	}
	svcCtx.policyState.Store(policy)

	if c.FileRpc != nil && !c.DisableFileService {
		ignoreRPCContent(filepb.File_application_file_rpc_desc_file_proto)
		svcCtx.FileRpcConn = zrpc.MustNewClient(*c.FileRpc, zrpc.WithDialOption(grpc.WithDefaultCallOptions(grpc.MaxCallSendMsgSize(12<<20), grpc.MaxCallRecvMsgSize(12<<20))))
		svcCtx.FileRpc = fileserviceclient.NewFileService(svcCtx.FileRpcConn)
	}
	if c.TenantRpc != nil {
		ignoreRPCContent(tenantpb.File_application_tenant_rpc_desc_tenant_proto)
		svcCtx.TenantRpc = tenantserviceclient.NewTenantService(zrpc.MustNewClient(*c.TenantRpc))
	}
	if c.AppRpc != nil {
		ignoreRPCContent(apppb.File_application_app_rpc_desc_app_proto)
		client := zrpc.MustNewClient(*c.AppRpc)
		svcCtx.AppAuthRpc = appauthserviceclient.NewAppAuthService(client)
		svcCtx.AppAdminRpc = appadminserviceclient.NewAppAdminService(client)
	}
	if c.AiRpc != nil {
		ignoreRPCContent(aipb.File_application_ai_rpc_desc_ai_proto)
		svcCtx.AiRpc = aiserviceclient.NewAiService(zrpc.MustNewClient(*c.AiRpc))
	}
	go casbinauth.WatchChanges(rdb, svcCtx.refreshPoliciesContext)

	return svcCtx
}

func ignoreRPCContent(descriptor protoreflect.FileDescriptor) {
	services := descriptor.Services()
	for i := 0; i < services.Len(); i++ {
		service := services.Get(i)
		for j := 0; j < service.Methods().Len(); j++ {
			zrpc.DontLogClientContentForMethod("/" + string(service.FullName()) + "/" + string(service.Methods().Get(j).Name()))
		}
	}
}

func (s *ServiceContext) PolicySnapshot() (revision, generatedAt, loadedAt int64) {
	state := s.policyState.Load()
	if state == nil {
		return 0, 0, 0
	}
	return state.revision, state.generatedAt, state.loadedAt
}

// PolicyForRevision 返回与身份版本匹配的快照，后续刷新不影响本次请求。
func (s *ServiceContext) PolicyForRevision(ctx context.Context, revision int64) (*Policy, error) {
	if revision <= 0 {
		return nil, errors.New("身份快照缺少策略版本")
	}
	current := s.policyState.Load()
	if current == nil || current.revision < revision {
		if err := s.refreshPoliciesAtLeast(ctx, revision); err != nil {
			return nil, err
		}
		current = s.policyState.Load()
	}
	if current == nil || current.revision != revision {
		return nil, errors.New("身份与策略版本不一致，请重新获取身份")
	}
	return current, nil
}

// 全量拉取并原子替换 enforcer；失败保留旧实例
func (s *ServiceContext) refreshPoliciesContext(ctx context.Context) error {
	return s.refreshPoliciesAtLeast(ctx, 0)
}

func (s *ServiceContext) refreshPoliciesAtLeast(ctx context.Context, required int64) error {
	// 同版并发请求只拉取一次全量策略。订阅通知没有目标版本，仍需主动核对。
	s.policyRefresh.Lock()
	defer s.policyRefresh.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if current, _, _ := s.PolicySnapshot(); required > 0 && current >= required {
		return nil
	}
	resp, err := s.CasbinRpc.ListPolicies(ctx, &adminpb.ListPoliciesRequest{})
	if err != nil {
		return err
	}
	if current := s.policyState.Load(); current != nil && resp.GetRevision() > 0 && current.revision >= resp.Revision {
		return nil
	}
	policy, err := NewPolicy(resp)
	if err != nil {
		return err
	}
	s.policyState.Store(policy)
	logx.Infof("casbin policies refreshed revision=%d", resp.Revision)
	return nil
}
