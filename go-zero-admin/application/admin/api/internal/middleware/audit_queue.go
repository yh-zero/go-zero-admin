package middleware

import (
	"context"
	"time"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/auditservice"
	"go-zero-admin/pkg/worker"
)

var auditMetrics = worker.NewAuditMetrics("api")

type AuditQueue = worker.AuditQueue[*adminpb.CreateAuditLogRequest]

func NewAuditQueue(client auditservice.AuditService) *AuditQueue {
	return worker.NewAuditQueue(auditMetrics, 2, func(ctx context.Context, record *adminpb.CreateAuditLogRequest) error {
		request, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, err := client.CreateAuditLog(request, record)
		return err
	})
}
