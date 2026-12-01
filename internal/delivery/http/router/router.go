package router

import (
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.uber.org/zap"

	_ "github.com/javidrasouli/cloud-capacity-api/docs/swagger"
	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/handler"
	"github.com/javidrasouli/cloud-capacity-api/internal/delivery/http/middleware"
	"github.com/javidrasouli/cloud-capacity-api/internal/telemetry"
)

type Timeouts struct {
	Request time.Duration
	Sweep   time.Duration
}

func New(
	allocationHandler *handler.AllocationHandler,
	adminHandler *handler.AdminHandler,
	healthHandler *handler.HealthHandler,
	log *zap.Logger,
	metrics *telemetry.Metrics,
	timeouts Timeouts,
) http.Handler {
	engine := gin.New()
	engine.Use(middleware.Telemetry(metrics))
	engine.Use(middleware.ErrorHandler())
	engine.RedirectTrailingSlash = false
	engine.HandleMethodNotAllowed = true
	engine.UseEscapedPath = true
	engine.UnescapePathValues = false

	engine.NoRoute(func(c *gin.Context) {
		if c.Request.RequestURI == "*" {
			if c.Request.ProtoAtLeast(1, 1) {
				c.Header("Connection", "close")
			}
			c.Status(http.StatusBadRequest)
			return
		}
		http.NotFound(c.Writer, c.Request)
	})
	engine.NoMethod(func(c *gin.Context) {
		methods := strings.Split(c.Writer.Header().Get("Allow"), ", ")
		sort.Strings(methods)
		c.Header("Allow", strings.Join(methods, ", "))
		http.Error(c.Writer, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	})

	getAndHead := []string{http.MethodGet, http.MethodHead}
	engine.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	engine.Match(getAndHead, "/healthz", healthHandler.Health)
	engine.Match(getAndHead, "/readyz", healthHandler.Ready)

	v1 := engine.Group("/v1", middleware.Timeout(timeouts.Request))
	v1.GET("/capacity", allocationHandler.Capacity)
	v1.POST("/allocations", allocationHandler.CreateAllocation)
	v1.GET("/allocations/:allocationID", allocationHandler.GetAllocation)
	v1.GET("/allocations/:allocationID/events", allocationHandler.ListEvents)
	v1.POST("/allocations/:allocationID/commit", allocationHandler.Commit)
	v1.POST("/allocations/:allocationID/cancel", allocationHandler.Cancel)
	v1.POST("/allocations/:allocationID/release", allocationHandler.Release)
	v1.GET("/customers/:customerID/allocations", allocationHandler.ListAllocations)
	v1.GET("/customers/:customerID/client-requests/:clientRequestID", allocationHandler.GetByClientRequest)

	adminRoutes := v1.Group("/admin")
	adminRoutes.POST("/regions", adminHandler.CreateRegion)
	adminRoutes.GET("/regions", adminHandler.ListRegions)
	adminRoutes.POST("/pools", adminHandler.CreatePool)
	adminRoutes.GET("/pools", adminHandler.ListPools)
	adminRoutes.PATCH("/pools/:regionID/:kind", adminHandler.UpdatePool)
	adminRoutes.POST("/products", adminHandler.CreateProduct)
	adminRoutes.PATCH("/products/:productID", adminHandler.UpdateProduct)
	adminRoutes.GET("/products", adminHandler.ListProducts)
	adminRoutes.POST("/customers", adminHandler.CreateCustomer)
	adminRoutes.GET("/customers", adminHandler.ListCustomers)
	adminRoutes.GET("/customers/:customerID", adminHandler.GetCustomer)
	adminRoutes.PUT("/customers/:customerID/contract", adminHandler.PutContract)
	engine.POST("/v1/admin/sweep", middleware.Timeout(timeouts.Sweep), adminHandler.Sweep)
	engine.POST("/internal/allocations/:allocationID/release", middleware.Timeout(timeouts.Request), allocationHandler.InternalRelease)

	return middleware.Boundary(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		escaped := r.URL.EscapedPath()
		if r.Method != http.MethodConnect && r.RequestURI != "*" {
			clean := path.Clean("/" + escaped)
			if clean != "/" && strings.HasSuffix(escaped, "/") {
				clean += "/"
			}
			if clean != escaped {
				target := url.URL{Path: clean, RawQuery: r.URL.RawQuery}
				http.Redirect(w, r, target.String(), http.StatusMovedPermanently)
				return
			}
		}
		engine.ServeHTTP(w, normalizeEscapedPath(r, escaped))
	}))
}

func normalizeEscapedPath(r *http.Request, escaped string) *http.Request {
	if !strings.Contains(escaped, "%") {
		return r
	}
	parts := strings.Split(escaped, "/")
	for i, part := range parts {
		decoded, err := url.PathUnescape(part)
		if err != nil {
			return r
		}
		if decoded != "." && decoded != ".." {
			parts[i] = url.PathEscape(decoded)
		}
	}
	normalized := strings.Join(parts, "/")
	if normalized == escaped {
		return r
	}
	request := r.Clone(r.Context())
	request.URL.RawPath = normalized
	return request
}
