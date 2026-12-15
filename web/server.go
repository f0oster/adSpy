package web

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"time"

	"f0oster/adspy/config"
	"f0oster/adspy/database"
	"f0oster/adspy/internal/ldapconn"

	"github.com/f0oster/gontsd"
)

//go:embed frontend/dist/*
var frontendFS embed.FS

// Server handles HTTP requests for the web interface.
type Server struct {
	db       *database.Database
	mux      *http.ServeMux
	addr     string
	resolver *gontsd.Resolver
	// staleAfter is how long the poller may be silent before the data is
	// reported as possibly out of date.
	staleAfter time.Duration
}

// NewServer creates a new web server instance.
func NewServer(db *database.Database, addr string, cfg config.ADSpyConfiguration) *Server {
	// Create LDAP client for SID/GUID resolution. Like the poller it uses
	// LDAPS (or StartTLS on port 389) with a channel-bound Kerberos bind;
	// the keytab is used when one is configured and the password otherwise.
	ldapServer := ldapconn.URL(cfg.DcFQDN, cfg.StartTLS)
	credential := "password"
	if cfg.KeytabFile != "" {
		credential = "keytab"
	}
	if cfg.TLSSkipVerify {
		log.Printf("WARNING: LDAPS certificate verification is disabled (LDAP_TLS_SKIP_VERIFY)")
	}
	log.Printf("Creating LDAP client: Server=%s, BaseDN=%s, Kerberos principal=%s (%s)", ldapServer, cfg.BaseDN, cfg.Username, credential)
	ldapClient, err := gontsd.NewLDAPClient(gontsd.LDAPConfig{
		Server:             ldapServer,
		BaseDN:             cfg.BaseDN,
		Username:           cfg.Username,
		Realm:              cfg.Realm,
		Password:           cfg.Password,
		KeytabFile:         cfg.KeytabFile,
		CAFile:             cfg.TLSCAFile,
		InsecureSkipVerify: cfg.TLSSkipVerify,
		UseTLS:             cfg.StartTLS,
	})

	var resolver *gontsd.Resolver
	if err != nil {
		log.Printf("Warning: Could not create LDAP client for SID resolution: %v", err)
		log.Printf("Falling back to well-known SID/GUID resolution only")
		resolver = gontsd.NewResolver()
	} else {
		resolver, err = gontsd.NewLDAPResolver(ldapClient)
		if err != nil {
			log.Printf("Warning: Could not create LDAP resolver: %v", err)
			log.Printf("Falling back to well-known SID/GUID resolution only")
			resolver = gontsd.NewResolver()
		} else {
			log.Printf("LDAP resolver initialized successfully")
		}
	}

	s := &Server{
		db:         db,
		mux:        http.NewServeMux(),
		addr:       addr,
		resolver:   resolver,
		staleAfter: cfg.StaleAfter,
	}
	s.registerRoutes()
	return s
}

// registerRoutes sets up all HTTP routes.
func (s *Server) registerRoutes() {
	// Liveness probe for containers and load balancers.
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)

	// API routes
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/objects", s.handleListObjects)
	s.mux.HandleFunc("GET /api/objects/by-dn", s.handleGetObjectByDN)
	s.mux.HandleFunc("GET /api/objects/{id}", s.handleGetObject)
	s.mux.HandleFunc("GET /api/objects/{id}/timeline", s.handleGetObjectTimeline)
	s.mux.HandleFunc("GET /api/versions/{id}", s.handleGetVersion)
	s.mux.HandleFunc("GET /api/versions/{id}/changes", s.handleGetVersionChanges)
	s.mux.HandleFunc("GET /api/changes", s.handleListChanges)
	s.mux.HandleFunc("GET /api/changed-attributes", s.handleListChangedAttributes)
	s.mux.HandleFunc("GET /api/failures", s.handleListFailures)
	s.mux.HandleFunc("POST /api/sddiff", s.handleSDDiff)
	s.mux.HandleFunc("POST /api/sdview", s.handleSDView)
	s.mux.HandleFunc("GET /api/object-types", s.handleGetObjectTypes)
	s.mux.HandleFunc("GET /api/naming-contexts", s.handleListNamingContexts)

	// Static file serving for Svelte app
	distFS, err := fs.Sub(frontendFS, "frontend/dist")
	if err != nil {
		log.Printf("Warning: Could not load embedded frontend: %v", err)
		return
	}

	fileServer := http.FileServer(http.FS(distFS))
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// For SPA routing: serve index.html for non-file requests
		path := r.URL.Path

		// Try to open the file
		f, err := distFS.Open(path[1:]) // Remove leading slash
		if err != nil {
			// File doesn't exist, serve index.html for SPA routing
			r.URL.Path = "/"
		} else {
			f.Close()
		}

		fileServer.ServeHTTP(w, r)
	})
}

// Start begins listening for HTTP requests.
func (s *Server) Start() error {
	log.Printf("Starting web server on %s", s.addr)
	return http.ListenAndServe(s.addr, s.mux)
}

// Handler returns the HTTP handler for use with custom servers.
func (s *Server) Handler() http.Handler {
	return s.mux
}
