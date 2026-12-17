package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"room9/internal/backup"
	"room9/internal/db"
	"room9/internal/handlers"
	"room9/internal/middleware"

	"github.com/gin-gonic/gin"
)

func spaHandler(distDir string) gin.HandlerFunc {
	fs := http.Dir(distDir)
	fileServer := http.FileServer(fs)
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		// If it starts with /api, return JSON 404
		if strings.HasPrefix(path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "Not found"})
			return
		}
		// Check if the file exists in dist
		f, err := fs.Open(path)
		if err != nil {
			// File not found → serve index.html for SPA routing
			c.File(distDir + "/index.html")
			return
		}
		f.Close()
		fileServer.ServeHTTP(c.Writer, c.Request)
	}
}

func main() {
	gin.SetMode(gin.ReleaseMode)

	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "/data/room9.db"
	}

	distDir := os.Getenv("DIST_DIR")
	if distDir == "" {
		distDir = "./web/dist"
	}

	database, err := db.Init(dbPath)
	if err != nil {
		log.Fatalf("failed to init db: %v", err)
	}

	// Periodic consistent DB snapshots (see internal/backup).
	backup.Start(database, backup.ConfigFromEnv())

	h := handlers.New(database)
	h.StartDailyReport()
	r := gin.Default()

	// ── API routes ──────────────────────────────────────────────────────────
	api := r.Group("/api")
	{
		api.POST("/auth/login", h.APILogin)
		api.POST("/auth/logout", h.APILogout)

		auth := api.Group("/")
		auth.Use(middleware.APIRequireAuth(database))
		{
			auth.GET("/auth/me", h.APIMe)
			auth.GET("/dashboard", h.APIDashboard)

			auth.GET("/customers", h.APICustomerList)
			auth.POST("/customers", h.APICustomerCreate)
			auth.PUT("/customers/:id", h.APICustomerUpdate)
			auth.DELETE("/customers/:id", h.APICustomerDelete)

			auth.GET("/menu", h.APIMenuList)
			auth.POST("/menu", h.APIMenuCreate)
			auth.PUT("/menu/:id", h.APIMenuUpdate)
			auth.DELETE("/menu/:id", h.APIMenuDelete)
			auth.PUT("/menu-kind", h.APIMenuSetKind) // move items between Menu and Retail (admin)

			auth.GET("/tables", h.APITableList)
			auth.POST("/tables", h.APITableCreate)
			auth.PUT("/table-prices", h.APITableBulkPrice)
			auth.PUT("/tables/:id", h.APITableUpdate)
			auth.DELETE("/tables/:id", h.APITableDelete)

			auth.GET("/bookings", h.APIBookingPage)
			auth.POST("/bookings/start", h.APIBookingStart)
			auth.GET("/bookings/:id", h.APIBookingDetail)
			auth.POST("/bookings/:id/end", h.APIBookingEnd)
			auth.POST("/bookings/:id/extend", h.APIBookingExtend)
			auth.POST("/bookings/:id/transfer", h.APIBookingTransfer)
			auth.POST("/bookings/:id/kitchen", h.APIKitchenSend)
			auth.GET("/bookings/:id/receipt", h.APIBookingReceipt)

			auth.POST("/orders", h.APIOrderCreate)
			auth.DELETE("/orders/:id", h.APIOrderDelete)

			auth.GET("/payments", h.APIPaymentList)

			auth.GET("/waitlist", h.APIWaitlistList)
			auth.POST("/waitlist", h.APIWaitlistAdd)
			auth.DELETE("/waitlist/:id", h.APIWaitlistRemove)

			auth.GET("/walk-in", h.APIWalkinList)
			auth.POST("/walk-in/checkout", h.APIWalkinCheckout)
			auth.GET("/walk-in/:id/receipt", h.APIWalkinReceipt)

			admin := auth.Group("/")
			admin.Use(middleware.APIRequireAdmin())
			{
				admin.GET("/reports", h.APIReportData)
				admin.POST("/reports/verify", h.APIReportsVerify)
				admin.DELETE("/payments/session/:id", h.APIDeleteSession)
				admin.DELETE("/payments/walkin/:id", h.APIDeleteWalkin)
				admin.PUT("/payments/:type/:id/method", h.APIPaymentMethodUpdate)
				admin.POST("/bookings/manual", h.APIManualSession)
				admin.POST("/import", h.APIImportDB)
				admin.POST("/export", h.APIExportDB)
				admin.POST("/reports/daily-email", h.APIDailyReportSend)
				admin.POST("/reports/daily-email/preview", h.APIDailyReportPreview)
				admin.GET("/charts", h.APICharts)
				admin.GET("/analytics", h.APIAnalytics)
				admin.GET("/expenses", h.APIExpenseList)
				admin.POST("/expenses", h.APIExpenseCreate)
				admin.PUT("/expenses/:id", h.APIExpenseUpdate)
				admin.DELETE("/expenses/:id", h.APIExpenseDelete)
				admin.GET("/users", h.APIUserList)
				admin.POST("/users", h.APIUserCreate)
				admin.PUT("/users/:id", h.APIUserUpdate)
				admin.DELETE("/users/:id", h.APIUserDelete)
				admin.GET("/settings", h.APISettingsGet)
				admin.PUT("/settings", h.APISettingsUpdate)
				admin.GET("/targets", h.APITargets)
				admin.PUT("/targets", h.APITargetsUpdate)
			}
		}
	}

	// ── React SPA (catch-all) ────────────────────────────────────────────────
	r.NoRoute(spaHandler(distDir))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("Room9 POS starting on :%s", port)
	srv := &http.Server{Addr: ":" + port, Handler: r}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	// On a redeploy Railway (or `docker stop`) sends SIGTERM to the old container.
	// Finish requests in flight, close the database cleanly (checkpoints the WAL)
	// and exit 0, so the old deployment isn't reported as crashed.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, os.Interrupt)
	sig := <-stop
	log.Printf("received %s, shutting down", sig)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	if err := database.Close(); err != nil {
		log.Printf("closing database: %v", err)
	}
	log.Printf("stopped cleanly")
}
