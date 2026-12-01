package userservicelogic

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"go-zero-admin/application/admin/rpc/internal/logic/securityevent"
	"go-zero-admin/application/admin/rpc/internal/svc"
)

func recordSecurityEvent(ctx context.Context, svcCtx *svc.ServiceContext, logger logx.Logger, event securityevent.Event) {
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if err := securityevent.Record(recordCtx, svcCtx.SysAuditLogModel, event); err != nil {
		logger.Errorf("record security event failed: %v", err)
	}
}
