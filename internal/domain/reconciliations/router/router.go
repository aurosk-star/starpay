package router

import (
	"github.com/casbin/casbin/v2"
	"github.com/gin-gonic/gin"

	reconciliationhandler "payment-gateway/internal/domain/reconciliations/handler"
	usersvc "payment-gateway/internal/domain/users/service"
	"payment-gateway/internal/platform/config"
	"payment-gateway/internal/platform/httpx"
)

func Register(group *gin.RouterGroup, handler reconciliationhandler.Handler, users usersvc.Service, enforcer *casbin.Enforcer, recovery ...config.RecoveryConfig) {
	protected := group.Group("")
	protected.Use(httpx.AdminAuthMiddleware(users, enforcer))
	protected.GET("/payment-reconciliations", handler.List)
	protected.GET("/payment-reconciliations/:id", handler.Get)
	protected.POST("/payment-reconciliations/:id/retry", handler.Retry)
	protected.GET("/payment-discrepancies", handler.ListDiscrepancies)
	protected.GET("/reconciliation-bills", handler.BillCoverage)
	if len(recovery) == 0 || recovery[0].BillImport {
		protected.POST("/reconciliation-bills/wechat", handler.ImportBill)
	}
	protected.GET("/payment-discrepancies/:id", handler.GetDiscrepancy)
	protected.GET("/payment-close-checks", handler.ListCloseChecks)
	if len(recovery) == 0 || recovery[0].DiscrepancyActions {
		protected.POST("/payment-discrepancies/:id/actions", handler.ApplyDiscrepancyAction)
	}
}
