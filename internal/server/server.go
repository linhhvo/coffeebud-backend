package server

import (
	"coffee-bud/internal/handlers"
	"coffee-bud/internal/middleware"
	"coffee-bud/internal/r2"
	"coffee-bud/internal/session"
	websocketServer "coffee-bud/internal/websocket"
	"database/sql"
	"net/http"
	"os"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

// NewRouter builds a fresh app instance against db. Env (JWT_SECRET,
// COOKIE_NAME, ALLOWED_ORIGIN, R2_*) is read here, so callers can change it
// between instances. Each router owns its in-memory session store.
func NewRouter(db *sql.DB) *gin.Engine {
	store := session.NewStore()
	r2.Init()

	/** WEBSOCKET  **/
	wsHub := websocketServer.NewHub()
	go wsHub.HandleMessage()

	/** API **/
	router := gin.Default()
	router.TrustedPlatform = "Fly-Client-IP"

	router.Use(func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	})

	router.Use(middleware.OriginCheck())

	router.Use(
		cors.New(
			cors.Config{
				AllowOrigins:     []string{os.Getenv("ALLOWED_ORIGIN")},
				AllowMethods:     []string{"GET", "POST", "PUT", "DELETE"},
				AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
				ExposeHeaders:    []string{"Content-Length"},
				AllowCredentials: true,
				MaxAge:           12 * time.Hour,
			},
		),
	)

	router.Use(middleware.ErrorHandler())

	api := router.Group("/api")
	authLimiter := middleware.RateLimit(rate.Every(time.Second), 30)
	syncLimiter := middleware.RateLimit(rate.Every(100*time.Millisecond), 150)

	/** ROUTES FOR PHYSICAL DEVICE INTERACTION **/
	api.POST("/sync/:deviceId", syncLimiter, handlers.AddDeviceHandler(wsHub, db)) // pair new device
	api.PUT("/sync/:deviceId", syncLimiter, handlers.SyncDataHandler(wsHub, db))
	api.GET("/sync/:deviceId/configs", syncLimiter, handlers.GetConfigByDeviceHandler(db))
	api.GET("/sync/:deviceId/avatars/:mood", syncLimiter, handlers.GetPetAvatarByDevice(db))

	/** ROUTES FOR CLIENT INTERACTION **/
	// websocket endpoint
	router.GET(
		"/ws",
		middleware.Authenticate(store),
		websocketServer.WebSocketHandler(wsHub),
	)

	api.POST("/auth/register", authLimiter, handlers.RegisterUserHandler(db))
	api.POST("/auth/login", authLimiter, handlers.UserLogInHandler(db, store))
	api.POST("/auth/logout", handlers.UserLogOutHandler(store))

	// endpoints that require token from client
	api.Use(middleware.Authenticate(store))
	{
		// check session
		api.GET("/auth/validate", handlers.ValidateUserHandler())
		// connect a device to user account
		api.POST("/devices/pair/:deviceId", handlers.PairDeviceHandler(db))

		// disconnect a device from user account
		api.DELETE("/devices/:deviceId", handlers.RemoveDeviceHandler(db))

		// get a list of devices connected to user account
		api.GET("/devices", handlers.GetDevicesByUser(db))

		// retrieve activity events for specific user account
		api.GET("/activities", handlers.GetActivitiesByUserHandler(db))

		// retrieve configs for specific user account
		api.GET("/configs", handlers.GetConfigByUserHandler(db))

		// update configs
		api.POST("/configs", handlers.UpdateConfigHandler(db))

		// get presigned URL for R2 uploads
		api.GET("/pet/avatars/presign", r2.GetR2UrlHandler())

		// update pet avatars
		api.POST("/pet/avatars", handlers.UpdatePetAvatarsHandler(db))

		// get pet avatars
		api.GET("/pet/avatars", handlers.GetPetAvatars(db))

		// get daily stat
		api.GET("/stat/daily", handlers.GetDailyStatHandler(db))

		// get weekly stat
		api.GET("/stat/weekly", handlers.GetWeeklyStatHandler(db))

		// get monthly stat
		api.GET("/stat/monthly", handlers.GetMonthlyStatHandler(db))
	}

	return router
}
