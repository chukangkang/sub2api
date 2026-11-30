// Command licenseserver 是 sub2api 的远程授权服务端。
//
// 用法：
//
//	LICENSE_ADMIN_TOKEN=xxx LICENSE_STORE_PATH=./data/licenses.json \
//	  ./licenseserver -addr :8090
//
// 客户端（sub2api 网关）通过下面三个配置项接入：
//
//	license.server_url: https://license.example.com
//	license.key:        lic_xxxx
//	license.state_file: data/license-state.json
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/licenseserver"

	"github.com/gin-gonic/gin"
)

func main() {
	addr := flag.String("addr", envOr("LICENSE_LISTEN_ADDR", ":8090"), "listen address")
	storePath := flag.String("store", envOr("LICENSE_STORE_PATH", "data/licenses.json"), "license store file")
	adminToken := flag.String("admin-token", os.Getenv("LICENSE_ADMIN_TOKEN"), "admin bearer token (empty disables the admin API)")
	release := flag.Bool("release", envOr("LICENSE_RELEASE", "") == "1", "run gin in release mode")
	flag.Parse()

	if *release {
		gin.SetMode(gin.ReleaseMode)
	}
	if strings.TrimSpace(*adminToken) == "" {
		log.Print("WARNING: LICENSE_ADMIN_TOKEN is empty; the admin API is disabled and no license can be issued")
	}

	store := licenseserver.NewStore(*storePath, time.Now)

	r := gin.New()
	r.Use(gin.Recovery())
	licenseserver.RegisterRoutes(r, store, *adminToken)

	server := &http.Server{
		Addr:              *addr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	log.Printf("license server listening on %s (store: %s)", *addr, *storePath)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("license server failed: %v", err)
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
