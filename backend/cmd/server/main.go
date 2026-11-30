package main

//go:generate go run github.com/google/wire/cmd/wire

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/sysutil"
	"github.com/Wei-Shaw/sub2api/internal/server/drain"
	"github.com/Wei-Shaw/sub2api/internal/server/graceful"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/setup"
	"github.com/Wei-Shaw/sub2api/internal/web"

	"github.com/gin-gonic/gin"
)

//go:embed VERSION
var embeddedVersion string

// Build-time variables (can be set by ldflags)
var (
	Version          = ""
	Commit           = "unknown"
	Date             = "unknown"
	BuildType        = "source" // "source" for manual builds, "release" for CI builds (set by ldflags)
	LicensePublicKey = "qnmdBw9L6pEU7QLuiHvbDk-va7XOLDdljDjVGUOJr-M"
)

const (
	machineCodePrefix = "mc1."
	licensePrefix     = "lic1."
	machineCodeSalt   = "sub2api-machine-code-salt-v1\n"
	licenseMessage    = "sub2api-license-v1\n"
)

type licenseIdentity struct {
	hostname    string
	machineID   string
	productUUID string
}
func init() {
	// 如果 Version 已通过 ldflags 注入（例如 -X main.Version=...），则不要覆盖。
	if strings.TrimSpace(Version) != "" {
		return
	}

	// 默认从 embedded VERSION 文件读取版本号（编译期打包进二进制）。
	Version = strings.TrimSpace(embeddedVersion)
	if Version == "" {
		Version = "0.0.0-dev"
	}
}

func main() {
	// Parse command line flags before heavy bootstrap so supervisor capability
	// probes (-graceful-check) and -version return immediately.
	setupMode := flag.Bool("setup", false, "Run setup wizard in CLI mode")
	showVersion := flag.Bool("version", false, "Show version information")
	gracefulCheck := flag.Bool(graceful.CheckFlag, false, "Internal probe for zero-downtime reload support")
	showMachineCode := flag.Bool("machine-code", false, "Print this machine's license registration code")
	serialNumber := flag.String("sn", "", "License serial number")
	flag.Parse()

	if *gracefulCheck {
		fmt.Println(graceful.CheckResponse)
		return
	}

	logger.InitBootstrap()
	defer logger.Sync()

	if *showVersion {
		log.Printf("Sub2API %s (commit: %s, built: %s)\n", Version, Commit, Date)
		return
	}

	if *showMachineCode {
		machineCode, err := registrationMachineCode()
		if err != nil {
			log.Printf("Unable to generate machine code: %v", err)
			return
		}
		fmt.Println(machineCode)
		return
	}

	if strings.TrimSpace(*serialNumber) == "" {
		log.Print("License serial number is required")
		return
	}
	valid, err := verifyLicense(*serialNumber)
	if err != nil {
		log.Printf("License verification failed: %v", err)
		return
	}
	if !valid {
		log.Print("License verification failed")
		return
	}

	// CLI setup mode runs directly without spawning a background supervisor.
	if *setupMode {
		if err := setup.RunCLI(); err != nil {
			log.Fatalf("Setup failed: %v", err)
		}
		return
	}

	// Resident process-level blue-green supervisor on Unix platforms (Linux, macOS, FreeBSD).
	if graceful.ShouldSupervise() {
		exePath, err := sysutil.ExecutablePath()
		if err != nil {
			log.Printf("Warning: could not resolve executable path for supervisor (%v); falling back to single-process mode", err)
		} else {
			exitCode := graceful.RunSupervisor(graceful.SupervisorConfig{
				ExecutablePath:         exePath,
				Args:                   os.Args[1:],
				ResolveAddress:         config.GetServerAddress,
				ResolveHardStopTimeout: config.GetServerShutdownHardTimeout,
			})
			if exitCode != 0 {
				logger.Sync()
				os.Exit(exitCode)
			}
			return
		}
	}

	rt, err := graceful.InitRuntime()
	if err != nil {
		log.Fatalf("Failed to initialize server runtime: %v", err)
	}
	defer rt.Close()

	// Check if setup is needed
	if setup.NeedsSetup() {
		// Check if auto-setup is enabled (for Docker deployment)
		if setup.AutoSetupEnabled() {
			log.Println("Auto setup mode enabled...")
			if err := setup.AutoSetupFromEnv(); err != nil {
				log.Fatalf("Auto setup failed: %v", err)
			}
			// Continue to main server after auto-setup
		} else {
			log.Println("First run detected, starting setup wizard...")
			runSetupServer(rt)
			return
		}
	}

	// Normal server mode
	runMainServer(rt)
}

func verifyLicense(serialNumber string) (bool, error) {
	identity, err := collectLicenseIdentity()
	if err != nil {
		return false, err
	}

	encodedPublicKey := strings.TrimSpace(LicensePublicKey)
	if encodedPublicKey == "" {
		return false, errors.New("license public key is not configured")
	}
	publicKey, err := base64.RawURLEncoding.Strict().DecodeString(encodedPublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return false, errors.New("license public key is invalid")
	}

	serialNumber = strings.TrimSpace(serialNumber)
	if !strings.HasPrefix(serialNumber, licensePrefix) {
		return false, errors.New("license serial number has an invalid format")
	}
	signature, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimPrefix(serialNumber, licensePrefix))
	if err != nil || len(signature) != ed25519.SignatureSize {
		return false, errors.New("license serial number has an invalid format")
	}

	machineCode := calculateMachineCode(identity)
	message := []byte(licenseMessage + machineCode)
	if !ed25519.Verify(ed25519.PublicKey(publicKey), message, signature) {
		return false, nil
	}
	return true, nil
}

func registrationMachineCode() (string, error) {
	identity, err := collectLicenseIdentity()
	if err != nil {
		return "", err
	}
	return calculateMachineCode(identity), nil
}

func collectLicenseIdentity() (licenseIdentity, error) {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = ""
	}

	// Machine identity is composed of exactly three required values:
	// hostname (--hostname), machine-id, and product-uuid. All three must be
	// present; the remaining DMI fields (serials) are intentionally excluded.
	// An environment variable may pin product-uuid per deployment.
	productUUID := readDMIValue("SUB2API_DMI_PRODUCT_UUID", "/sys/class/dmi/id/product_uuid")

	identity := licenseIdentity{
		hostname:    hostname,
		machineID:   readFirstIdentityFile("/etc/machine-id", "/var/lib/dbus/machine-id"),
		productUUID: productUUID,
	}
	missing := make([]string, 0, 3)
	if normalizeLicenseValue(identity.hostname) == "" {
		missing = append(missing, "hostname")
	}
	if normalizeLicenseValue(identity.machineID) == "" {
		missing = append(missing, "machine-id")
	}
	if normalizeLicenseValue(identity.productUUID) == "" {
		missing = append(missing, "product-uuid")
	}
	if len(missing) > 0 {
		return licenseIdentity{}, errors.New("required machine identity is unavailable: " + strings.Join(missing, ", "))
	}
	return identity, nil
}

func readFirstIdentityFile(paths ...string) string {
	for _, path := range paths {
		value := readIdentityFile(path)
		if normalizeLicenseValue(value) != "" {
			return value
		}
	}
	return ""
}

func readIdentityFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// readDMIValue returns the DMI value from the environment variable when set
// and non-empty, otherwise from the sysfs file.
func readDMIValue(envKey, path string) string {
	if value := os.Getenv(envKey); normalizeLicenseValue(value) != "" {
		return value
	}
	return readIdentityFile(path)
}

func calculateMachineCode(identity licenseIdentity) string {
	digest := sha256.Sum256([]byte(machineCodeSalt + identity.canonical()))
	return machineCodePrefix + hex.EncodeToString(digest[:])
}

func (identity licenseIdentity) canonical() string {
	return "sub2api-machine-v2\n" +
		"hostname=" + normalizeLicenseValue(identity.hostname) + "\n" +
		"machine-id=" + normalizeLicenseValue(identity.machineID) + "\n" +
		"product-uuid=" + normalizeLicenseValue(identity.productUUID) + "\n"
}

func normalizeLicenseValue(value string) string {
	var builder strings.Builder
	builder.Grow(len(value))
	space := false
	for i := 0; i < len(value); i++ {
		character := value[i]
		if isASCIISpace(character) {
			space = builder.Len() > 0
			continue
		}
		if space {
			builder.WriteByte(' ')
			space = false
		}
		if character >= 'A' && character <= 'Z' {
			character += 'a' - 'A'
		}
		builder.WriteByte(character)
	}
	return builder.String()
}

func isASCIISpace(character byte) bool {
	switch character {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	default:
		return false
	}
}

func runSetupServer(rt *graceful.Runtime) {
	r := gin.New()
	r.Use(middleware.Recovery())
	r.Use(middleware.CORS(config.CORSConfig{}))
	r.Use(middleware.SecurityHeaders(config.CSPConfig{Enabled: true, Policy: config.DefaultCSPPolicy}, nil))

	// Register setup routes
	setup.RegisterRoutes(r)

	// Serve embedded frontend if available
	if web.HasEmbeddedFrontend() {
		r.Use(web.ServeEmbeddedFrontend())
	}

	addr := config.GetServerAddress()
	if ln := rt.Listener(); ln != nil {
		addr = ln.Addr().String()
	}
	log.Printf("Setup wizard available at http://%s", addr)
	log.Println("Complete the setup wizard to configure Sub2API")

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)

	server := &http.Server{
		Addr:              addr,
		Handler:           r,
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       120 * time.Second,
		Protocols:         protocols,
	}

	serveErrCh := startHTTPServer(server, rt.Listener())
	if err := rt.NotifyReady(); err != nil {
		log.Printf("Warning: failed to notify supervisor of setup server readiness: %v", err)
	}

	select {
	case err := <-serveErrCh:
		if err != nil {
			log.Fatalf("Failed to start setup server: %v", err)
		}
	case sig := <-waitShutdownChan(rt):
		if sig.Mode == graceful.ModeBlueGreenDrain {
			rt.PrepareBlueGreenDrain(server, sig)
		}
		shutdownServer(server, config.ServerConfig{
			ShutdownTimeoutSeconds:       5,
			GracefulReloadTimeoutSeconds: 30,
		}, sig, nil)
	}
}

func runMainServer(rt *graceful.Runtime) {
	cfg, err := config.LoadForBootstrap()
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}
	if err := logger.Init(logger.OptionsFromConfig(cfg.Log)); err != nil {
		log.Fatalf("Failed to initialize logger: %v", err)
	}
	if cfg.RunMode == config.RunModeSimple {
		log.Println("WARNING: Running in SIMPLE mode - billing and quota checks are DISABLED")
	}

	buildInfo := handler.BuildInfo{
		Version:   Version,
		BuildType: BuildType,
	}

	app, err := initializeApplication(buildInfo)
	if err != nil {
		log.Fatalf("Failed to initialize application: %v", err)
	}
	defer app.Cleanup()
	if app.PluginManager != nil {
		if err := app.PluginManager.Start(context.Background()); err != nil {
			log.Printf("Plugin manager started in degraded state: %v", err)
		}
	}
	if app.PromptAudit != nil {
		if err := app.PromptAudit.Start(context.Background()); err != nil {
			// Startup continues so unrelated APIs stay up. Fail-closed (unavailable)
			// applies only when a persisted blocking policy was observed; without
			// blocking intent, Prompt Audit stays ModeOff so the gateway remains
			// usable and administrators can still disable the feature (#4560).
			log.Printf("Prompt Audit started in degraded state: %v", err)
		}
	}

	listenAddr := app.Server.Addr
	if ln := rt.Listener(); ln != nil {
		listenAddr = ln.Addr().String()
	}

	serveErrCh := startHTTPServer(app.Server, rt.Listener())
	if err := rt.NotifyReady(); err != nil {
		log.Printf("Warning: failed to notify supervisor of readiness: %v", err)
	}
	log.Printf("Server started on %s (pid=%d, boot_id=%s)", listenAddr, os.Getpid(), sysutil.BootID())

	var stopBackground func()
	if app.Lifecycle != nil {
		stopBackground = app.Lifecycle.StopBackground
	}

	select {
	case err := <-serveErrCh:
		if err != nil {
			log.Fatalf("Failed to start server: %v", err)
		}
	case sig := <-waitShutdownChan(rt):
		log.Printf("Shutting down server (pid=%d, mode=%d)...", os.Getpid(), sig.Mode)
		if sig.Mode == graceful.ModeBlueGreenDrain {
			rt.PrepareBlueGreenDrain(app.Server, sig)
		}
		shutdownServer(app.Server, cfg.Server, sig, stopBackground)
		log.Println("Server exited")
	}
}

func startHTTPServer(server *http.Server, inherited net.Listener) <-chan error {
	errCh := make(chan error, 1)
	go func() {
		var err error
		if inherited != nil {
			err = server.Serve(inherited)
		} else {
			err = server.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		close(errCh)
	}()
	return errCh
}

func waitShutdownChan(rt *graceful.Runtime) <-chan graceful.ShutdownSignal {
	ch := make(chan graceful.ShutdownSignal, 1)
	go func() {
		ch <- rt.WaitShutdown()
	}()
	return ch
}

// shutdownServer gracefully drains in-flight HTTP and gateway WebSocket sessions.
//
//   - ModeBlueGreenDrain (new green worker is already READY on the shared socket):
//     stops background queue/cron consumers immediately, closes this worker's
//     listener FD so all new connections route to the green worker, and waits up to
//     GracefulReloadTimeoutSeconds (default 600s) for active HTTP/SSE/WebSocket
//     sessions to complete. If a full service stop (PreemptCh) arrives mid-drain,
//     tightens the remaining deadline to ShutdownTimeoutSeconds.
//   - ModeServiceStop (SIGTERM/SIGINT):
//     optionally serves for ShutdownDrainSeconds with /health=503 (for external
//     load balancers), closes the listener, and waits up to ShutdownTimeoutSeconds.
func shutdownServer(server *http.Server, cfg config.ServerConfig, sig graceful.ShutdownSignal, onDrainStart func()) {
	drain.Begin()
	// Stop background schedulers/consumers asynchronously so slow in-flight
	// background jobs never block server.Shutdown (HTTP/2 GOAWAY, listener close)
	// or eat into the shutdown deadline; app.Cleanup joins the same sync.Once
	// before closing Redis/DB.
	if onDrainStart != nil {
		go onDrainStart()
	}

	stopTimeout := time.Duration(cfg.ShutdownTimeoutSeconds) * time.Second
	if stopTimeout <= 0 {
		stopTimeout = 5 * time.Second
	}

	if sig.Mode == graceful.ModeServiceStop {
		drainDelay := time.Duration(cfg.ShutdownDrainSeconds) * time.Second
		if drainDelay > 0 {
			log.Printf("Draining: /health reports 503, serving for %s before closing listener", drainDelay)
			timer := time.NewTimer(drainDelay)
			select {
			case <-timer.C:
			case <-sig.ForceAbortCh:
				timer.Stop()
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("Server forced to shutdown: %v", err)
		}
		// Wait for tracked gateway WebSockets when graceful drain or extended timeout is configured.
		if drainDelay > 0 || cfg.ShutdownTimeoutSeconds > 5 {
			if open := drain.WaitWebSocketSessions(ctx); open > 0 {
				log.Printf("Shutdown timeout reached with %d WebSocket sessions still open", open)
			}
		}
		return
	}

	// ModeBlueGreenDrain: replacement worker is already accepting connections.
	reloadTimeout := time.Duration(cfg.GracefulReloadTimeoutSeconds) * time.Second
	if reloadTimeout <= 0 {
		reloadTimeout = 600 * time.Second
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Tighten deadline if a full service stop or force abort arrives during a long drain.
	doneWatch := make(chan struct{})
	defer close(doneWatch)
	go func() {
		reloadTimer := time.NewTimer(reloadTimeout)
		defer reloadTimer.Stop()
		select {
		case <-doneWatch:
			return
		case <-reloadTimer.C:
			cancel()
		case <-sig.ForceAbortCh:
			cancel()
		case <-sig.PreemptCh:
			preemptTimer := time.NewTimer(stopTimeout)
			defer preemptTimer.Stop()
			select {
			case <-doneWatch:
			case <-preemptTimer.C:
				cancel()
			case <-sig.ForceAbortCh:
				cancel()
			}
		}
	}()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("Retiring worker forced to close HTTP connections: %v", err)
	}
	if open := drain.WaitWebSocketSessions(ctx); open > 0 {
		log.Printf("Retiring worker drain timeout reached with %d WebSocket sessions still open", open)
	}
}
