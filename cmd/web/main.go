package main

import (
	"context"
	"flag"
	"log"
	"strings"

	"f0oster/adspy/config"
	"f0oster/adspy/database"
	"f0oster/adspy/web"
)

func main() {
	addr := flag.String("addr", "", "Listen address, such as 127.0.0.1:8080. Overrides WEB_LISTEN_ADDR")
	flag.Parse()

	adSpyConfig := config.LoadEnvConfig(".env")
	listenAddr := adSpyConfig.WebListenAddr
	if *addr != "" {
		listenAddr = *addr
	}

	ctx := context.Background()
	db := database.NewDatabase(adSpyConfig.AdSpyDsn, adSpyConfig.ManagementDsn)
	if err := db.Connect(ctx); err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer db.Close()

	webServer := web.NewServer(db, listenAddr, adSpyConfig)
	// A listen address without a host, such as ":8080", is reachable on localhost.
	displayAddr := listenAddr
	if strings.HasPrefix(displayAddr, ":") {
		displayAddr = "localhost" + displayAddr
	}
	log.Printf("Starting web interface at http://%s (listening on %s)", displayAddr, listenAddr)
	if err := webServer.Start(); err != nil {
		log.Fatalf("Web server error: %v", err)
	}
}
