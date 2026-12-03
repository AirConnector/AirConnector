package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"airconnector/internal/auth"
	"airconnector/internal/config"
	appcrypto "airconnector/internal/crypto"
	"airconnector/internal/db"
	"airconnector/internal/handler"
	"airconnector/internal/maintenance"
	"airconnector/internal/middleware"
	"airconnector/internal/service"
)

//go:embed all:webdist
var embeddedWeb embed.FS

// These values are replaced in release builds with -ldflags.
var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "unknown"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-v", "version":
			fmt.Printf("AirConnector %s\ncommit: %s\nbuilt: %s\n", version, commit, buildTime)
			return
		case "rotate-key":
			runRotateKey(os.Args[2:])
			return
		case "--help", "-h", "help":
			printUsage()
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
			printUsage()
			os.Exit(2)
		}
	}
	runServer()
}

func printUsage() {
	fmt.Println(`AirConnector - lightweight WebSSH and SFTP manager

Usage:
  airconnector                           Start the HTTP server
  airconnector --version                 Print version, commit and build time
  airconnector rotate-key --old=KEY --new=KEY [--db=/data/webssh.db]
                                         Re-encrypt all credential columns with a new master key`)
}

func runRotateKey(args []string) {
	flags := flag.NewFlagSet("rotate-key", flag.ContinueOnError)
	oldKeyRaw := flags.String("old", "", "old master key (64 hex characters or 32-byte base64)")
	newKeyRaw := flags.String("new", "", "new master key (64 hex characters or 32-byte base64)")
	dbPath := flags.String("db", "", "SQLite database path (defaults to APP_DB_PATH or ./data/webssh.db)")
	flags.SetOutput(os.Stderr)
	if err := flags.Parse(args); err != nil {
		os.Exit(2)
	}
	if *oldKeyRaw == "" || *newKeyRaw == "" {
		flags.Usage()
		os.Exit(2)
	}
	oldKey, err := config.DecodeMasterKey(*oldKeyRaw)
	if err != nil {
		log.Fatalf("rotate-key: invalid --old: %v", err)
	}
	newKey, err := config.DecodeMasterKey(*newKeyRaw)
	if err != nil {
		log.Fatalf("rotate-key: invalid --new: %v", err)
	}
	if *dbPath == "" {
		*dbPath = strings.TrimSpace(os.Getenv("APP_DB_PATH"))
		if *dbPath == "" {
			*dbPath = "./data/webssh.db"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	result, err := maintenance.RotateMasterKey(ctx, *dbPath, oldKey, newKey)
	if err != nil {
		log.Fatalf("rotate-key failed, transaction rolled back: %v", err)
	}
	fmt.Printf("Master key rotation complete: %d host rows, %d credential rows\n", result.Hosts, result.Credentials)
}

func runServer() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("AirConnector configuration error: %v", err)
	}

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("AirConnector database error: %v", err)
	}
	defer database.Close()

	generatedPassword, seeded, err := db.SeedAdmin(database, cfg.InitAdminUser, cfg.InitAdminPass)
	if err != nil {
		log.Fatalf("AirConnector initial administrator error: %v", err)
	}
	if seeded {
		if generatedPassword != "" {
			fmt.Printf("\n  AirConnector initial administrator created\n  Username: %s\n  Password: %s\n  Change this password after signing in.\n\n",
				cfg.InitAdminUser, generatedPassword)
		} else {
			log.Printf("initial administrator %q created from APP_INIT_ADMIN_PASS", cfg.InitAdminUser)
		}
	}

	cipher, err := appcrypto.NewAESGCM(cfg.MasterKey)
	if err != nil {
		log.Fatalf("AirConnector crypto error: %v", err)
	}
	jwtManager := auth.NewJWTManager(cfg.JWTSecret)
	ticketManager := auth.NewTicketManager()
	loginLimiter := auth.NewLoginLimiter()
	sshClient := &service.SSHClient{DB: database, Cipher: cipher}
	sftpPool := service.NewSFTPPool(sshClient, 10*time.Minute)
	defer sftpPool.Close()
	sessionHub := service.NewSessionHub(
		sshClient,
		time.Duration(cfg.PTYGraceSeconds)*time.Second,
		cfg.PTYBufferKB*1024,
		time.Duration(cfg.SSHReconnectTimeoutSeconds)*time.Second,
	)
	defer sessionHub.CloseAll()

	transferManager := service.NewServerTransferManager(sftpPool)

	authHandler := &handler.AuthHandler{
		DB: database, JWT: jwtManager, Limiter: loginLimiter,
		Tickets: ticketManager, AuthMode: cfg.AuthMode,
	}
	userHandler := &handler.UserHandler{DB: database, Hub: sessionHub, Pool: sftpPool}
	hostHandler := &handler.HostHandler{DB: database, Cipher: cipher, SSH: sshClient, Pool: sftpPool, Hub: sessionHub}
	credentialHandler := &handler.CredentialHandler{DB: database, Cipher: cipher, SSH: sshClient, Pool: sftpPool}
	commandHandler := &handler.CommandHandler{DB: database}
	wsHandler := &handler.WSSSHHandler{DB: database, SSH: sshClient, Hub: sessionHub}
	sftpHandler := &handler.SFTPHandler{DB: database, SSH: sshClient, Pool: sftpPool, Transfers: transferManager}
	adminHandler := &handler.AdminHandler{
		DB:   database,
		Info: handler.VersionInfo{Version: version, Commit: commit, BuildTime: buildTime},
	}

	router, err := buildRouter(
		authHandler, userHandler, hostHandler, credentialHandler, commandHandler,
		wsHandler, sftpHandler, adminHandler, cfg.TrustedProxies,
		&middleware.Auth{DB: database, JWT: jwtManager, Tickets: ticketManager},
		cfg.AuthMode,
	)
	if err != nil {
		log.Fatalf("AirConnector route error: %v", err)
	}

	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No WriteTimeout: terminal WebSockets and file transfers are long-lived.
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("AirConnector listening on %s (database: %s)", cfg.ListenAddr, cfg.DBPath)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("AirConnector HTTP error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("AirConnector shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("AirConnector shutdown error: %v", err)
	}
}

func buildRouter(
	authHandler *handler.AuthHandler,
	userHandler *handler.UserHandler,
	hostHandler *handler.HostHandler,
	credentialHandler *handler.CredentialHandler,
	commandHandler *handler.CommandHandler,
	wsHandler *handler.WSSSHHandler,
	sftpHandler *handler.SFTPHandler,
	adminHandler *handler.AdminHandler,
	trustedProxies []string,
	authMiddleware *middleware.Auth,
	authMode string,
) (*gin.Engine, error) {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.HandleMethodNotAllowed = true
	var proxyErr error
	if len(trustedProxies) == 0 {
		proxyErr = router.SetTrustedProxies(nil)
	} else {
		proxyErr = router.SetTrustedProxies(trustedProxies)
	}
	if proxyErr != nil {
		return nil, fmt.Errorf("invalid APP_TRUSTED_PROXIES: %w", proxyErr)
	}
	router.Use(gin.Recovery())
	router.Use(middleware.SecurityHeaders())
	router.Use(accessLogger())

	webFS, err := fs.Sub(embeddedWeb, "webdist")
	if err != nil {
		return nil, fmt.Errorf("open embedded frontend: %w", err)
	}
	indexHTML, err := fs.ReadFile(webFS, "index.html")
	if err != nil {
		return nil, fmt.Errorf("read embedded index.html: %w", err)
	}

	api := router.Group("/api")
	api.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok", "name": "AirConnector"})
	})
	api.POST("/auth/login", authHandler.Login)

	private := api.Group("")
	private.Use(authMiddleware.RequireAuth())
	{
		private.GET("/auth/me", authHandler.Me)
		private.POST("/auth/change-password", authHandler.ChangePassword)
		// Single-use ticket for WebSocket/download URLs (browser APIs that
		// cannot set an Authorization header).
		private.POST("/auth/ticket", authHandler.IssueTicket)
		private.GET("/auth/mode", authHandler.GetAuthMode)

		private.GET("/hosts", hostHandler.List)
		private.GET("/hosts/groups", hostHandler.Groups)
		private.POST("/hosts/import-ssh-config", hostHandler.ImportSSHConfig)
		private.POST("/hosts/ping", hostHandler.Ping)
		private.POST("/hosts", hostHandler.Create)
		private.GET("/hosts/:id", hostHandler.Get)
		private.PUT("/hosts/:id", hostHandler.Update)
		private.DELETE("/hosts/:id", hostHandler.Delete)
		private.POST("/hosts/:id/test", hostHandler.Test)
		private.POST("/hosts/:id/trust-host-key", hostHandler.TrustHostKey)
		private.POST("/hosts/:id/deploy-key", credentialHandler.DeployKey)
		private.GET("/hosts/:id/tmux-sessions", hostHandler.ListTmuxSessions)
		private.DELETE("/hosts/:id/tmux-sessions/:name", hostHandler.DeleteTmuxSession)

		private.GET("/credentials", credentialHandler.List)
		private.POST("/credentials", credentialHandler.Create)
		private.POST("/credentials/generate-key", credentialHandler.GenerateKey)
		private.GET("/credentials/:id/public-key", credentialHandler.PublicKey)
		private.PUT("/credentials/:id", credentialHandler.Update)
		private.DELETE("/credentials/:id", credentialHandler.Delete)

		private.GET("/commands", commandHandler.List)
		private.GET("/commands/match", commandHandler.Match)
		private.POST("/commands", commandHandler.Create)
		private.PUT("/commands/:id", commandHandler.Update)
		private.DELETE("/commands/:id", commandHandler.Delete)

		private.GET("/sftp/:hostId/list", sftpHandler.List)
		private.POST("/sftp/:hostId/mkdir", sftpHandler.Mkdir)
		private.POST("/sftp/:hostId/rename", sftpHandler.Rename)
		private.DELETE("/sftp/:hostId/remove", sftpHandler.Remove)
		private.GET("/sftp/:hostId/read", sftpHandler.Read)
		private.PUT("/sftp/:hostId/write", sftpHandler.Write)
		private.POST("/sftp/:hostId/upload", sftpHandler.Upload)
		private.GET("/sftp/:hostId/download", sftpHandler.Download)
		private.POST("/sftp/:hostId/archive-download", sftpHandler.ArchiveDownload)
		private.POST("/sftp/:hostId/extract", sftpHandler.Extract)
		private.POST("/sftp/:hostId/chmod", sftpHandler.Chmod)
		private.GET("/sftp/:hostId/raw", sftpHandler.Raw)
		private.POST("/sftp/:hostId/search", sftpHandler.Search)
		private.GET("/sftp/:hostId/bookmarks", sftpHandler.ListBookmarks)
		private.POST("/sftp/:hostId/bookmarks", sftpHandler.CreateBookmark)
		private.DELETE("/sftp/:hostId/bookmarks/:bookmarkId", sftpHandler.DeleteBookmark)
		private.POST("/sftp/transfer", sftpHandler.StartServerTransfer)
		private.GET("/sftp/transfer/:taskId", sftpHandler.GetServerTransfer)
		private.POST("/sftp/transfer/:taskId/cancel", sftpHandler.CancelServerTransfer)

		private.GET("/ws/ssh/:hostId", wsHandler.Connect)
		private.GET("/ws/sftp/:hostId/tail", sftpHandler.Tail)

		if authMode == config.AuthModeMulti {
			admin := private.Group("/users")
			admin.Use(middleware.RequireAdmin())
			{
				admin.GET("", userHandler.List)
				admin.POST("", userHandler.Create)
				admin.PUT("/:id", userHandler.Update)
				admin.POST("/:id/password", userHandler.ResetPassword)
				admin.DELETE("/:id", userHandler.Delete)
			}
		}

		systemAdmin := private.Group("/admin")
		systemAdmin.Use(middleware.RequireAdmin())
		{
			systemAdmin.GET("/version", adminHandler.Version)
			systemAdmin.GET("/backup", adminHandler.Backup)
		}
	}

	router.NoRoute(func(c *gin.Context) {
		requestPath := c.Request.URL.Path
		if strings.HasPrefix(requestPath, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "接口不存在"})
			return
		}

		rel := strings.TrimPrefix(path.Clean(requestPath), "/")
		if rel == "" || rel == "." {
			serveIndex(c, indexHTML)
			return
		}
		if data, readErr := fs.ReadFile(webFS, rel); readErr == nil {
			contentType := mime.TypeByExtension(path.Ext(rel))
			if contentType == "" {
				contentType = http.DetectContentType(data)
			}
			if strings.HasPrefix(rel, "assets/") {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				c.Header("Cache-Control", "public, max-age=3600")
			}
			c.Data(http.StatusOK, contentType, data)
			return
		}

		if strings.HasPrefix(rel, "assets/") {
			c.Status(http.StatusNotFound)
			return
		}
		// Client-side routes fall back to the embedded application shell.
		serveIndex(c, indexHTML)
	})

	return router, nil
}

func serveIndex(c *gin.Context, index []byte) {
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", index)
}

func accessLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		// Never log the query string: WebSocket and native download URLs carry
		// a short-lived access token there for browser APIs that cannot set headers.
		log.Printf("%s %s %d %s", c.Request.Method, c.Request.URL.Path, c.Writer.Status(), time.Since(start).Round(time.Millisecond))
	}
}
