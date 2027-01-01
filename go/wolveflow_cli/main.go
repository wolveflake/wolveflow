// Copyright 2023-2026 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package wolveflow_cli is the client half of the wolveflow command: register
// an HTTP endpoint as a capability, chain capabilities into a service, run it
// and read each step's output. The local runtime (serve or demo) is
// dispatched by the command's main package and is not handled here.
//
// It speaks the public /v1 HTTP API and nothing else, so it works the same
// against the local runtime and the hosted service.
package wolveflow_cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Version is what `wolveflow version` prints. The wolveflow binary sets it
// from its link-time version (see release/build.sh).
var Version = "dev"

const usageText = `wolveflow: compose HTTP endpoints and AI into services, run them, read every step

Usage:
  wolveflow demo [--http-port PORT]
        Run two sample support requests and inspect them in the local console.
  wolveflow serve [--allow-local-network] [flags]
        Run the local runtime: API, web UI and MCP endpoint at http://127.0.0.1:8080.
        "wolveflow serve --help" lists its flags.
  wolveflow add <url> [--name NAME] [--retries N] [--doc TEXT]
        Register an HTTP endpoint as a capability.
  wolveflow chain <service> <capability>... [--map STEP.FIELD=SOURCE.PATH]
        Save a service that runs the capabilities in order.
  wolveflow run <service> [key=value ...] [--input JSON] [--no-wait] [--timeout 60s]
        Run a service and print each step's output.
  wolveflow trace <run-id>
        Print each step's status and output for a run.
  wolveflow ls
        List services and capabilities.
  wolveflow apply <file.json>...
        Save processor or service definitions written as JSON.
  wolveflow login [--no-browser]
        Sign in to the hosted service in your browser. Not needed locally.
  wolveflow whoami
        Show which user and organization your commands run as.
  wolveflow logout
        Remove the saved sign-in from this machine.
  wolveflow version
        Print the version.

Connection (the flag goes before the command, or use the environment):
  --url URL    WOLVEFLOW_URL      default http://127.0.0.1:8080 (local runtime)
               WOLVEFLOW_API_KEY  organization API key, for scripts and CI;
                                  takes precedence over a saved sign-in

Hosted service:
  export WOLVEFLOW_URL=https://wolveflake.io
  wolveflow login

Example:
  wolveflow serve &
  wolveflow add https://acme.dev/verify --name verify_user
  wolveflow add https://acme.dev/refunds --name create_refund
  wolveflow chain refund verify_user create_refund --map create_refund.order=entry.order
  wolveflow run refund order=A-1042

A capability is a registered HTTP endpoint (a "processor" in the API and UI).
Each step's endpoint receives {"inputs": {<step>: <output>}, "input": {<mapped fields>}}
and whatever JSON object it returns becomes that step's output.
`

type app struct {
	client *client
	out    io.Writer
	store  *credStore
	getenv func(string) string
	// openBrowser is swappable so tests can stand in for the user.
	openBrowser func(url string) error
	// pollEvery is how often `run` checks whether a run has finished.
	pollEvery time.Duration
}

// Run runs one client command (every command but serve and demo) and returns the
// process exit code. Environment variables are read through getenv.
func Run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	return run(ctx, args, getenv, stdout, stderr)
}

// run is the testable entrypoint. It returns the process exit code.
func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	return runWith(ctx, args, withLegacyEnv(getenv), stdout, stderr, openBrowser)
}

// withLegacyEnv lets each WOLVEFLOW_* variable fall back to its WOLVE_* name,
// which the standalone wolve client used.
func withLegacyEnv(getenv func(string) string) func(string) string {
	return func(key string) string {
		if v := getenv(key); v != "" {
			return v
		}
		if rest, ok := strings.CutPrefix(key, "WOLVEFLOW_"); ok {
			return getenv("WOLVE_" + rest)
		}
		return ""
	}
}

// runWith is run with the browser launcher supplied by the caller.
func runWith(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer, browser func(string) error) int {
	if len(args) == 1 && args[0] == "--version" {
		fmt.Fprintf(stdout, "wolveflow %s\n", Version)
		return 0
	}
	global := flag.NewFlagSet("wolveflow", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	baseURL := global.String("url", firstNonEmpty(getenv(envURL), defaultURL), "")
	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usageText)
			return 0
		}
		fmt.Fprintf(stderr, "wolveflow: %v\n\n%s", err, usageText)
		return 2
	}
	rest := global.Args()
	if len(rest) == 0 || rest[0] == "help" {
		fmt.Fprint(stdout, usageText)
		return 0
	}
	if rest[0] == "version" {
		fmt.Fprintf(stdout, "wolveflow %s\n", Version)
		return 0
	}

	store, err := defaultCredStore(getenv)
	if err != nil {
		fmt.Fprintf(stderr, "wolveflow: %v\n", err)
		return 1
	}
	a := &app{
		client:      newClient(*baseURL, getenv(envAPIKey)),
		out:         stdout,
		store:       store,
		getenv:      getenv,
		openBrowser: browser,
		pollEvery:   250 * time.Millisecond,
	}
	if !a.client.usingAPIKey {
		a.client.loadBearer = a.storedToken
	}
	commands := map[string]func(context.Context, []string) error{
		"add":    a.add,
		"chain":  a.chain,
		"run":    a.run,
		"trace":  a.trace,
		"ls":     a.ls,
		"apply":  a.apply,
		"login":  a.login,
		"logout": a.logout,
		"whoami": a.whoami,
	}
	cmd, ok := commands[rest[0]]
	if !ok {
		fmt.Fprintf(stderr, "wolveflow: unknown command %q\n\n%s", rest[0], usageText)
		return 2
	}
	if err := cmd(ctx, rest[1:]); err != nil {
		var usage *usageError
		if errors.As(err, &usage) {
			fmt.Fprintf(stderr, "wolveflow %s: %v\n", rest[0], err)
			return 2
		}
		fmt.Fprintf(stderr, "wolveflow %s: %v\n", rest[0], err)
		return 1
	}
	return 0
}

// usageError marks a mistake in how a command was invoked (exit code 2).
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...)}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// parseInterspersed parses flags that may appear before, between or after
// positional arguments (`wolveflow add <url> --name x`), which the flag package
// does not do by itself. It returns the positional arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, usagef("%v", err)
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func checkID(kind, id string) error {
	if !idPattern.MatchString(id) {
		return usagef("%s name %q must use only letters, digits, '_', '-' and '.', and start with a letter or digit", kind, id)
	}
	return nil
}

// nameFromURL derives a capability name from the last path segment of its
// endpoint: https://acme.dev/v1/create-refund -> create-refund.
func nameFromURL(u *url.URL) string {
	base := path.Base(strings.TrimRight(u.Path, "/"))
	if base == "." || base == "/" || !idPattern.MatchString(base) {
		return ""
	}
	return base
}

// ---- add ----

func (a *app) add(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	name := fs.String("name", "", "")
	retries := fs.Int("retries", 2, "")
	doc := fs.String("doc", "", "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("expected one endpoint URL, e.g. wolveflow add https://acme.dev/refunds --name create_refund")
	}
	endpoint, err := url.Parse(pos[0])
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" {
		return usagef("%q is not an http(s) URL", pos[0])
	}
	if *retries < 0 {
		return usagef("--retries must be 0 or more")
	}
	id := firstNonEmpty(*name, nameFromURL(endpoint))
	if id == "" {
		return usagef("cannot derive a name from %q: pass --name", pos[0])
	}
	if err := checkID("capability", id); err != nil {
		return err
	}

	updated, err := a.client.saveProcessor(ctx, processor{
		ID:            id,
		Documentation: *doc,
		HTTP:          &httpProcessor{Lambdas: []lambda{{URL: endpoint.String()}}, MaxRetries: *retries},
	})
	if err != nil {
		return err
	}
	verb := "registered"
	if updated {
		verb = "updated"
	}
	fmt.Fprintf(a.out, "✓ capability '%s' %s -> %s\n", id, verb, endpoint)
	return nil
}

// ---- chain ----

// multiFlag collects a repeatable string flag.
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// buildChain turns an ordered list of capabilities into a service whose step
// N takes the output of step N-1 (the first step takes the run's input).
// A capability used twice gets a numbered step name: shout, shout_2.
func buildChain(service string, capabilities, mappings []string) (workflowCfg, error) {
	cfg := workflowCfg{ID: service, Name: service}
	seen := map[string]int{}
	byName := map[string]int{}
	for i, capability := range capabilities {
		if err := checkID("capability", capability); err != nil {
			return cfg, err
		}
		seen[capability]++
		name := capability
		if n := seen[capability]; n > 1 {
			name = fmt.Sprintf("%s_%d", capability, n)
		}
		byName[name] = i
		cfg.Steps = append(cfg.Steps, step{ID: i + 1, Name: name, Inputs: []int{i}, ProcessorID: capability})
	}

	for _, m := range mappings {
		dest, source, ok := strings.Cut(m, "=")
		stepName, field, okDest := strings.Cut(dest, ".")
		if !ok || !okDest || field == "" || source == "" {
			return cfg, usagef("--map %q must look like STEP.FIELD=SOURCE.PATH, e.g. create_refund.order=entry.order", m)
		}
		i, known := byName[stepName]
		if !known {
			return cfg, usagef("--map %q names step %q, which is not in this service (steps: %s)", m, stepName, stepNames(cfg.Steps))
		}
		sourceStep, _, _ := strings.Cut(source, ".")
		if j, isStep := byName[sourceStep]; sourceStep != "entry" && (!isStep || j >= i) {
			return cfg, usagef("--map %q reads from %q, which must be \"entry\" or a step that runs before %q", m, sourceStep, stepName)
		}
		if cfg.Steps[i].InputMappings == nil {
			cfg.Steps[i].InputMappings = map[string]string{}
		}
		cfg.Steps[i].InputMappings[field] = source
	}
	return cfg, nil
}

func stepNames(steps []step) string {
	names := make([]string, len(steps))
	for i, s := range steps {
		names[i] = s.Name
	}
	return strings.Join(names, " -> ")
}

func (a *app) chain(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("chain", flag.ContinueOnError)
	var mappings multiFlag
	fs.Var(&mappings, "map", "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return usagef("expected a service name and at least one capability, e.g. wolveflow chain refund verify_user create_refund")
	}
	if err := checkID("service", pos[0]); err != nil {
		return err
	}
	cfg, err := buildChain(pos[0], pos[1:], mappings)
	if err != nil {
		return err
	}
	if err := a.client.saveWorkflow(ctx, cfg); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "✓ service '%s' saved (%s)\n", cfg.ID, stepNames(cfg.Steps))
	return nil
}

// ---- run ----

// parseEntry builds the run input from an optional JSON object (inline, or
// @file) plus key=value pairs. A value that parses as JSON keeps its type
// (count=3, tags=["a"]); anything else is a string.
func parseEntry(inputJSON string, pairs []string) (map[string]any, error) {
	entry := map[string]any{}
	if inputJSON != "" {
		raw := []byte(inputJSON)
		if strings.HasPrefix(inputJSON, "@") {
			var err error
			if raw, err = os.ReadFile(inputJSON[1:]); err != nil {
				return nil, fmt.Errorf("read --input file: %w", err)
			}
		}
		if err := json.Unmarshal(raw, &entry); err != nil {
			return nil, usagef("--input must be a JSON object: %v", err)
		}
	}
	for _, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || key == "" {
			return nil, usagef("input %q must look like key=value", pair)
		}
		var parsed any
		if json.Unmarshal([]byte(value), &parsed) == nil {
			entry[key] = parsed
		} else {
			entry[key] = value
		}
	}
	return entry, nil
}

func terminal(status string) bool {
	switch status {
	case "COMPLETED", "FAILED", "CANCELLED":
		return true
	}
	return false
}

func (a *app) run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	input := fs.String("input", "", "")
	noWait := fs.Bool("no-wait", false, "")
	timeout := fs.Duration("timeout", 60*time.Second, "")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return usagef("expected a service name, e.g. wolveflow run refund order=A-1042")
	}
	entry, err := parseEntry(*input, pos[1:])
	if err != nil {
		return err
	}

	runID, err := a.client.trigger(ctx, pos[0], entry)
	if err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) && strings.Contains(apiErr.Message, "not found") {
			return fmt.Errorf("service %q not found: list services with `wolveflow ls`", pos[0])
		}
		return err
	}
	if *noWait {
		fmt.Fprintf(a.out, "run %s started\n", runID)
		return nil
	}

	deadline := time.Now().Add(*timeout)
	for {
		state, err := a.client.getState(ctx, runID)
		// The run may not be readable for a moment after the trigger returns.
		var apiErr *apiError
		if err != nil && !(errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound) {
			return err
		}
		if err == nil && terminal(state.Status) {
			if err := a.printTrace(ctx, state); err != nil {
				return err
			}
			if state.Status != "COMPLETED" {
				return fmt.Errorf("run %s ended %s", runID, state.Status)
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("run %s is still in progress after %s: check it later with `wolveflow trace %s`", runID, *timeout, runID)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(a.pollEvery):
		}
	}
}

// ---- trace ----

func (a *app) trace(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return usagef("expected one run id, e.g. wolveflow trace 8ee9444a-...")
	}
	state, err := a.client.getState(ctx, args[0])
	if err != nil {
		return err
	}
	return a.printTrace(ctx, state)
}

func (a *app) printTrace(ctx context.Context, state workflowState) error {
	mark := "✓"
	if state.Status != "COMPLETED" {
		mark = "✗"
		if !terminal(state.Status) {
			mark = "…"
		}
	}
	fmt.Fprintf(a.out, "%s run %s %s\n", mark, state.WorkflowID, state.Status)

	// Step names live in the service definition. The trace is still useful
	// without them, so a failed lookup falls back to step numbers.
	names := map[int]string{}
	var order []int
	if cfg, err := a.client.getWorkflowCfg(ctx, state.WorkflowCfgID); err == nil {
		for _, s := range cfg.Steps {
			names[s.ID] = s.Name
			order = append(order, s.ID)
		}
	}
	if len(order) == 0 {
		for key := range state.Steps {
			if id, err := strconv.Atoi(key); err == nil && id != 0 {
				order = append(order, id)
			}
		}
	}
	sort.Ints(order)

	width := 0
	for _, id := range order {
		if names[id] == "" {
			names[id] = fmt.Sprintf("step %d", id)
		}
		width = max(width, len(names[id]))
	}

	for _, id := range order {
		st, started := state.Steps[strconv.Itoa(id)]
		if !started {
			fmt.Fprintf(a.out, "  %-*s  not run\n", width, names[id])
			continue
		}
		detail := ""
		switch {
		case st.Status == "COMPLETED" && st.EventID != "":
			payload, err := a.client.getEventPayload(ctx, st.EventID)
			if err != nil {
				detail = fmt.Sprintf("(output unavailable: %v)", err)
			} else {
				detail = "-> " + compactJSON(payload)
			}
		case st.Status == "FAILED":
			detail = "(no output recorded: check that the capability's endpoint is reachable and returns a JSON object)"
		}
		fmt.Fprintf(a.out, "  %-*s  %s  %s\n", width, names[id], st.Status, detail)
	}
	return nil
}

func compactJSON(raw json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return string(raw)
	}
	const limit = 2000
	if buf.Len() > limit {
		return buf.String()[:limit] + "... (truncated)"
	}
	return buf.String()
}

// ---- ls ----

func (a *app) ls(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return usagef("takes no arguments")
	}
	workflows, processors, err := a.client.listConfigs(ctx)
	if err != nil {
		return err
	}
	sort.Slice(workflows, func(i, j int) bool { return workflows[i].ID < workflows[j].ID })
	sort.Slice(processors, func(i, j int) bool { return processors[i].ID < processors[j].ID })

	fmt.Fprintf(a.out, "Services (%d)\n", len(workflows))
	for _, w := range workflows {
		steps := make([]string, len(w.Steps))
		for i, s := range w.Steps {
			steps[i] = firstNonEmpty(s.Name, s.ProcessorID)
		}
		fmt.Fprintf(a.out, "  %s  %s\n", w.ID, strings.Join(steps, " -> "))
	}
	fmt.Fprintf(a.out, "Capabilities (%d)\n", len(processors))
	for _, p := range processors {
		target := "(built-in)"
		if p.HTTP != nil && len(p.HTTP.Lambdas) > 0 {
			target = p.HTTP.Lambdas[0].URL
		}
		fmt.Fprintf(a.out, "  %s  %s\n", p.ID, target)
	}
	return nil
}

// ---- apply ----

// apply saves definitions written as JSON files in the API's own format:
// {"processor": {...}} or {"workflow_cfg": {...}}.
func (a *app) apply(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return usagef("expected one or more JSON files")
	}
	for _, file := range args {
		raw, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("read %s: %w", file, err)
		}
		var doc struct {
			Processor   json.RawMessage `json:"processor"`
			WorkflowCfg json.RawMessage `json:"workflow_cfg"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return fmt.Errorf("%s is not valid JSON: %w", file, err)
		}
		var id struct {
			ID string `json:"id"`
		}
		switch {
		case doc.Processor != nil:
			_ = json.Unmarshal(doc.Processor, &id)
			body := map[string]any{"processor": doc.Processor}
			err := a.client.do(ctx, http.MethodPost, "/v1/processors", body, nil)
			var apiErr *apiError
			if errors.As(err, &apiErr) && strings.Contains(apiErr.Message, "already exists") && id.ID != "" {
				err = a.client.do(ctx, http.MethodPut, "/v1/processors/"+url.PathEscape(id.ID), body, nil)
			}
			if err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			fmt.Fprintf(a.out, "✓ capability '%s' saved (%s)\n", id.ID, file)
		case doc.WorkflowCfg != nil:
			_ = json.Unmarshal(doc.WorkflowCfg, &id)
			if err := a.client.saveWorkflow(ctx, doc.WorkflowCfg); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			fmt.Fprintf(a.out, "✓ service '%s' saved (%s)\n", id.ID, file)
		default:
			return fmt.Errorf("%s: expected a top-level \"processor\" or \"workflow_cfg\" object", file)
		}
	}
	return nil
}
