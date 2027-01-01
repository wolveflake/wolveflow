// Copyright 2023-2027 wolveflake LLC
// SPDX-License-Identifier: Apache-2.0

// Package triage runs the bundled support example against a fresh local runtime.
package triage

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

//go:embed processors/*.json services/*.json
var definitions embed.FS

// Desk serves fixture data only. The runtime dispatches these HTTP requests
// in memory so the demo never needs access to the developer's network.
func Desk(w http.ResponseWriter, r *http.Request) {
	type fields = map[string]any
	var req struct{ Input fields }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Input == nil {
		http.Error(w, "expected processor input", http.StatusBadRequest)
		return
	}
	in := req.Input
	var out fields
	switch r.URL.Path {
	case "/ticket":
		out = fields{"ticket_id": "DEMO-" + fmt.Sprint(in["queue"]), "customer": in["customer"], "queue": in["queue"], "message": in["message"], "routing_reason": in["reason"]}
	case "/billing/account":
		out = fields{"customer": in["customer"], "found": true, "plan": "Pro", "invoices": []string{"INV-1042", "INV-1043"}, "duplicate_invoices": []string{"INV-1043"}}
	case "/billing/reply":
		out = fields{"ticket_id": in["ticket_id"], "desk": "billing", "reply": fmt.Sprintf("We found a duplicate charge on your %v plan. We'll review invoice INV-1043.", in["plan"])}
	case "/support/status":
		out = fields{"incidents": []string{"Dashboard unavailable"}, "open_incidents": []string{"INC-311"}}
	case "/support/reply":
		out = fields{"ticket_id": in["ticket_id"], "desk": "technical", "reply": "We're investigating the dashboard outage under INC-311."}
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

type api struct {
	base   string
	client *http.Client
}

func (a api) request(ctx context.Context, path string, body []byte, result any) error {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+"/v1/"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("%s %s: %s %s", method, path, res.Status, msg)
	}
	if result == nil {
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	return json.NewDecoder(res.Body).Decode(result)
}

func (a api) run(ctx context.Context, message string) (string, error) {
	body, err := json.Marshal(map[string]any{"workflow_cfg_id": "support-triage", "entrypoint": map[string]string{"customer": "acme", "message": message}})
	if err != nil {
		return "", err
	}
	var run struct{ WorkflowID string }
	if err := a.request(ctx, "workflows/trigger", body, &run); err != nil {
		return "", err
	}
	for {
		var state struct{ WorkflowState struct{ Status string } }
		if err := a.request(ctx, "workflows/"+run.WorkflowID, nil, &state); err != nil {
			return "", err
		}
		switch state.WorkflowState.Status {
		case "COMPLETED":
			return run.WorkflowID, nil
		case "FAILED", "CANCELLED":
			return "", fmt.Errorf("run %s: %s", run.WorkflowID, state.WorkflowState.Status)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Start registers the same definitions as run.sh, then triggers the service
// directly so users can repeat the experiment from the console.
func Start(ctx context.Context, base, host string, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	a := api{base, &http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	defer a.client.CloseIdleConnections()
	processors, err := definitions.ReadDir("processors")
	if err != nil {
		return err
	}
	register := func(path, file string) error {
		data, err := definitions.ReadFile(file)
		if err != nil {
			return err
		}
		data = bytes.ReplaceAll(data, []byte("127.0.0.1:9098"), []byte(host))
		return a.request(ctx, path, data, nil)
	}
	for _, p := range processors {
		if err := register("processors", "processors/"+p.Name()); err != nil {
			return err
		}
	}
	for _, service := range []string{"billing-desk", "tech-desk", "support-triage"} {
		if err := register("configs/workflow", "services/"+service+".json"); err != nil {
			return err
		}
	}
	fmt.Fprintln(out, "Wolveflow • Support triage (mock routing and sample data)")
	for _, message := range []string{"I was charged twice on my last invoice, please refund one.", "The dashboard shows an error and won't load."} {
		id, err := a.run(ctx, message)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "\n%q\n  Completed → %s/app/workflows/%s\n", message, base, id)
	}
	fmt.Fprintf(out, "\nExplore runs at %s/app or press Ctrl+C to stop.\n", base)
	return nil
}
