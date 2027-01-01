// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package local_runtime is the local runtime: the whole workflow engine, HTTP
// API, web UI and MCP endpoint in one process with all state in memory. The
// wolveflow command runs it as `wolveflow serve`.
package local_runtime

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"github.com/wolveflake/wolveflow/examples/triage"
	"github.com/wolveflake/wolveflow/go/common/auth"
	"github.com/wolveflake/wolveflow/go/common/logger"
	"github.com/wolveflake/wolveflow/go/common/safehttp"
	"github.com/wolveflake/wolveflow/go/common/server"
	"github.com/wolveflake/wolveflow/go/common/web"
	"github.com/wolveflake/wolveflow/go/integrations"
	airouter "github.com/wolveflake/wolveflow/go/lambdas/ai_router/server"
	"github.com/wolveflake/wolveflow/go/mcp"
	"github.com/wolveflake/wolveflow/go/secret_manager"
	"github.com/wolveflake/wolveflow/go/triggers"
	"github.com/wolveflake/wolveflow/go/triggers/cron"
	"github.com/wolveflake/wolveflow/go/wolveflow_memory"
	"github.com/wolveflake/wolveflow/web/console"
)

// The fixed tenant every local request runs as. Webhook URLs therefore take
// the form /v1/hooks/local/<path>.
const (
	localOrgID  = "local"
	localUserID = "local-user"
)

// The AI Router is served inside this process: lambda calls to this host are
// answered by its handler without opening a connection (see
// wolveflow_memory.NewInProcessClient). --integration-url ai_router=... still
// points it at a separately run router instead.
const (
	aiRouterInProcessHost = "ai-router.in-process"
	aiRouterInProcessURL  = "http://" + aiRouterInProcessHost + "/v1/ai_router/lambda"
)

// serveFlags are Serve's flags. They are package state because Serve is a
// process entrypoint that runs once.
var serveFlags = flag.NewFlagSet("wolveflow serve", flag.ContinueOnError)

var (
	grpcPort = serveFlags.Int("grpc-port", 8090, "gRPC server port")
	httpPort = serveFlags.Int("http-port", 8080, "HTTP server port")
	host     = serveFlags.String("host", "127.0.0.1", "HTTP and gRPC listen interface. Every client that can reach either listener has owner access.")

	allowRemote       = serveFlags.Bool("allow-unauthenticated-remote", false, "Allow remote clients owner access to the HTTP and gRPC listeners")
	allowLocalNetwork = serveFlags.Bool("allow-local-network", false, "Let processors and integrations call localhost and private-network addresses (e.g. an API you are developing on localhost:3000)")

	// integrationURLs overrides connector lambda URLs (name=url), since the
	// registry defaults are cluster-internal addresses.
	integrationURLs = map[string]string{}

	// Workflow configuration flags
	workflowConfigFile = serveFlags.String("workflow-config", "", "Path to workflow config JSON file")
	workflowConfigJSON = serveFlags.String("workflow-json", "", "Inline workflow config JSON string")

	// Trigger configuration flags
	triggersConfigFile = serveFlags.String("triggers-config", "", "Path to triggers config JSON file")
	triggersConfigJSON = serveFlags.String("triggers-json", "", "Inline triggers config JSON string")
	externalBaseURL    = serveFlags.String("external-url", "", "External base URL for webhook endpoints (e.g., https://api.example.com)")
	enableCron         = serveFlags.Bool("enable-cron", true, "Enable cron trigger scheduling")
)

func init() {
	serveFlags.Usage = func() {
		fmt.Fprint(serveFlags.Output(), "Usage: wolveflow serve [flags]\n\nRun the local runtime: API, web UI and MCP endpoint on one port, state in memory.\n\nFlags:\n")
		serveFlags.PrintDefaults()
	}
	serveFlags.Func("integration-url", "Override an integration's connector URL as name=url (repeatable), e.g. ai_router=http://localhost:9080/v1/ai_router/lambda", func(v string) error {
		name, url, ok := strings.Cut(v, "=")
		if !ok || strings.TrimSpace(name) == "" {
			return fmt.Errorf("expected name=url, got %q", v)
		}
		integrationURLs[strings.TrimSpace(name)] = url
		return nil
	})
}

// listenAddress validates the shared HTTP and gRPC bind address before startup.
func listenAddress(host string, allowRemote bool) (string, error) {
	if strings.EqualFold(host, "localhost") {
		return "127.0.0.1", nil
	}
	if !allowRemote && !net.ParseIP(host).IsLoopback() {
		return "", fmt.Errorf("--host %q requires --allow-unauthenticated-remote because reachable clients have owner access", host)
	}
	return host, nil
}

// Serve runs the local runtime until it is interrupted and returns the
// process exit code. args are the flags that follow `wolveflow serve`. It is a
// process entrypoint: call it once, from main. extensions add services that
// are not part of the open-source runtime; `wolveflow serve` passes none.
func Serve(args []string, extensions ...wolveflow_memory.Extension) int {
	return serve(args, false, extensions...)
}

// Demo runs a loopback-only instance with sample support tickets.
func Demo(args []string) int {
	flags := flag.NewFlagSet("wolveflow demo", flag.ContinueOnError)
	port := flags.Int("http-port", 8080, "Local console port (0 selects a free port)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	logger.WarningsOnly()
	return serve([]string{fmt.Sprintf("--http-port=%d", *port), "--grpc-port=0"}, true)
}

func serve(args []string, demo bool, extensions ...wolveflow_memory.Extension) int {
	if err := serveFlags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if serveFlags.NArg() > 0 {
		fmt.Fprintf(serveFlags.Output(), "wolveflow serve: unexpected argument %q\n", serveFlags.Arg(0))
		serveFlags.Usage()
		return 2
	}

	listenHost, err := listenAddress(*host, *allowRemote)
	if err != nil {
		fmt.Fprintln(serveFlags.Output(), err)
		return 2
	}

	// Initialize logger
	log := logger.S()
	log.Info("Starting wolveflow memory service...")

	// Create a context that is canceled when an interrupt signal (like Ctrl+C) is received.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// Outbound calls refuse localhost and private addresses by default: a
	// remote lambda can return a sub-workflow naming any URL, which must not
	// reach services on the developer's machine unless they asked for it.
	if *allowLocalNetwork {
		safehttp.SetAllowLocalNetwork(true)
		log.Warn("--allow-local-network: workflows may call localhost and private-network addresses, including URLs supplied by remote lambdas")
	} else {
		log.Info("Processors cannot call localhost or private-network addresses; start with --allow-local-network to allow it")
	}

	lambdaTargets := map[string]string{"ai_router": aiRouterInProcessURL}
	for name, url := range integrationURLs {
		lambdaTargets[name] = url
	}
	if err := integrations.SetLambdaTargets(lambdaTargets); err != nil {
		log.Fatalf("Invalid --integration-url: %v", err)
	}
	// Lambda calls keep the SSRF-guarded client; the in-process router
	// and demo hosts are dispatched without making a connection.
	handlers := map[string]http.Handler{aiRouterInProcessHost: airouter.NewLambdaHandler(nil)}
	if demo {
		safehttp.EnableDemoHost()
		handlers[safehttp.DemoHost] = http.HandlerFunc(triage.Desk)
	}
	lambdaClient := wolveflow_memory.NewInProcessClient(safehttp.NewClient(30*time.Second), handlers)
	if lambdaTargets["ai_router"] == aiRouterInProcessURL {
		log.Info("AI Router runs in this process. Processors with provider \"mock\" need no API key; for anthropic or openai, store the key as a secret or set ANTHROPIC_API_KEY / OPENAI_API_KEY")
	}

	// Single-user runtime: there is no authentication provider, so every
	// request runs as the local owner. That is only safe on a trusted
	// interface.
	if !net.ParseIP(listenHost).IsLoopback() {
		log.Warnw("Listening on a non-loopback interface: every caller that can reach this port gets owner access", "host", *host)
	}
	localOwner := auth.Identity{OrgID: localOrgID, UserID: localUserID, OrgRole: auth.RoleOwner}

	// Create composite server (gRPC + HTTP)
	srv, err := server.NewCompositeServer(ctx, server.Params{
		GrpcPort: *grpcPort,
		HttpPort: *httpPort,
		Host:     listenHost,
		Id:       "wolveflow-memory-service",
		GrpcServerOptions: []grpc.ServerOption{
			grpc.ChainUnaryInterceptor(auth.FixedIdentityUnaryInterceptor(localOwner)),
			grpc.ChainStreamInterceptor(auth.FixedIdentityStreamInterceptor(localOwner)),
		},
	})
	if demo && errors.Is(err, syscall.EADDRINUSE) {
		// The demo picks a free gRPC port, so this is the HTTP port.
		fmt.Fprintf(os.Stderr, "wolveflow demo: port %d is in use; try wolveflow demo --http-port 0\n", *httpPort)
		return 1
	}
	if err != nil {
		log.Fatalf("Failed to create composite server: %v", err)
	}

	// No authentication means the HTTP API must not be drivable from web
	// pages in the developer's browser. Inbound webhook paths skip the Host
	// check so they stay reachable through tunnels; the trigger's own
	// signature check (when configured) authenticates them.
	localOnly, err := web.LocalOnlyMiddleware(web.LocalOnlyParams{
		PublicPathPrefixes: []string{"/v1/hooks/", "/v1/webhooks/"},
	})
	if err != nil {
		log.Fatalf("Failed to configure HTTP guard: %v", err)
	}
	srv.HTTPRouter.Use(localOnly)

	// Build trigger params
	initialTriggers, err := triggers.LoadTriggersConfig(*triggersConfigFile, *triggersConfigJSON)
	if err != nil {
		log.Fatalf("Failed to load triggers config: %v", err)
	}
	if len(initialTriggers) > 0 {
		log.Infow("Loaded initial triggers from config", "count", len(initialTriggers))
	}

	var cronScheduler *cron.CronTriggerScheduler
	if *enableCron {
		cronScheduler = cron.NewCronTriggerScheduler()
		cronScheduler.Start()
		log.Info("Cron scheduler enabled")
	}

	triggerParams := triggers.TriggerServiceParams{
		ExternalBaseURL: *externalBaseURL,
		CronScheduler:   cronScheduler,
		InitialTriggers: initialTriggers,
	}

	// Create wolveflow memory service
	// This binary keeps run state in memory only, so workflows that ask for
	// durable execution are refused rather than silently run ephemerally.
	params := wolveflow_memory.WolveflowMemoryServiceParams{
		Server:                 srv,
		Triggers:               triggerParams,
		RejectDurableWorkflows: true,
		HTTPClient:             lambdaClient,
		// Secrets live in memory with everything else; there is no cluster
		// to store them in.
		SecretService: secret_manager.NewLocalSecretService(),
		Extensions:    extensions,
	}

	wolveflowService, err := wolveflow_memory.NewWolveflowMemoryService(ctx, params)
	if err != nil {
		log.Fatalf("Failed to create wolveflow memory service: %v", err)
	}
	defer func() {
		if err := wolveflowService.Close(); err != nil {
			log.Errorf("Error closing wolveflow memory service: %v", err)
		}
	}()

	// Load and register workflow configurations
	workflows, err := wolveflow_memory.LoadWorkflowsConfig(*workflowConfigFile, *workflowConfigJSON)
	if err != nil {
		log.Fatalf("Failed to load workflow config: %v", err)
	}
	for _, wf := range workflows {
		if wf.GetIsDurable() {
			log.Fatalf("Workflow %q sets is_durable=true, but this runtime keeps run state in memory only. Set is_durable=false to run it here.", wf.GetId())
		}
		if err := wolveflowService.RegisterWorkflowConfig(ctx, wf); err != nil {
			log.Fatalf("Failed to register workflow %q: %v", wf.GetId(), err)
		}
		log.Infow("Registered workflow config", "id", wf.GetId(), "name", wf.GetName())
	}

	// MCP endpoint for agents. It translates tool calls into requests to this
	// process's own /v1 API, so it sees exactly what HTTP clients see.
	selfHTTP := loopbackAddr(srv.HttpAddrPort())
	mcpURL := "http://" + selfHTTP + "/mcp"
	mcpService := mcp.NewService("http://"+selfHTTP, mcp.OAuthConfig{ResourceURL: mcpURL})
	srv.HTTPRouter.Handle("/mcp", mcpService.Handler())
	log.Infof("MCP endpoint: %s (connect with: claude mcp add --transport http wolveflow %s)", mcpURL, mcpURL)

	// Web UI: the local console (web/console), the runtime pages of the
	// hosted app without its sign-in or marketing site. runtime-config.js
	// tells the shared pages they talk to a local runtime.
	srv.HTTPRouter.HandleFunc("/runtime-config.js", localRuntimeConfigHandler).Methods(http.MethodGet)
	srv.HTTPRouter.NotFoundHandler = console.ServeFrontend(log)
	log.Infof("Web UI: http://%s/", selfHTTP)

	log.Info("Ready to accept requests")

	if demo {
		// The listeners are already bound. Serve must run while the demo calls the API.
		done := make(chan error, 1)
		go func() { done <- srv.Serve() }()
		if err := triage.Start(ctx, "http://"+selfHTTP, safehttp.DemoHost, os.Stdout); err != nil {
			interrupted := ctx.Err() != nil
			stop()
			<-done
			srv.Stop()
			if interrupted {
				return 0
			}
			fmt.Fprintln(os.Stderr, "wolveflow demo:", err)
			return 1
		}
		err = <-done
	} else {
		err = srv.Serve()
	}
	if err != nil {
		log.Fatalf("Failed to serve: %v", err)
	}

	log.Info("Shutting down server...")
	srv.Stop()
	return 0
}

// loopbackAddr turns a listen address into one this process can dial and
// print: an unspecified host (0.0.0.0, ::) becomes 127.0.0.1.
func loopbackAddr(hostport string) string {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return hostport
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// localRuntimeConfigHandler serves the web app's runtime configuration. It
// deliberately sets no sign-in key or analytics ID.
func localRuntimeConfigHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("window.__WOLVEFLOW_RUNTIME_CONFIG__ = {\"localMode\":true};\n"))
}
