package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

const (
	demoEmail    = "demo@eventra.dev"
	demoPassword = "demo-password-123"
	demoOrg      = "Acme Shop"
	settleLimit  = 2 * time.Minute
)

func main() {
	apiURL := flag.String("api", "http://localhost:8080", "Eventra API base URL")
	hooksAddr := flag.String("hooks", "127.0.0.1:9090", "address for the demo webhook receiver")
	flag.Parse()

	if err := run(*apiURL, *hooksAddr); err != nil {
		fmt.Fprintln(os.Stderr, "seed error:", err)
		os.Exit(1)
	}
}

func run(apiURL, hooksAddr string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	receiver := newReceiver()
	server := &http.Server{Addr: hooksAddr, Handler: receiver, ReadHeaderTimeout: 5 * time.Second}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.ListenAndServe() }()
	defer server.Close()

	api, err := newClient(apiURL)
	if err != nil {
		return err
	}
	if err := api.ready(ctx); err != nil {
		return fmt.Errorf("the API is not reachable at %s (run make run-api and make run-worker first): %w", apiURL, err)
	}

	if err := seed(ctx, api, "http://"+hooksAddr); err != nil {
		return err
	}
	receiver.setCRMDown(false)

	fmt.Println()
	fmt.Println("Demo data is ready.")
	fmt.Println("  Dashboard:  http://localhost:5173")
	fmt.Printf("  Login:      %s / %s\n", demoEmail, demoPassword)
	fmt.Println("  Emails:     http://localhost:8025")
	fmt.Println("  Database:   http://localhost:8081")
	fmt.Println()
	fmt.Println("The CRM webhook is back online now: open a failed \"Payment alerts\" execution")
	fmt.Println("and click \"Retry failed actions\" to show a manual retry succeeding.")
	fmt.Printf("Keeping the demo webhook receiver running on %s. Press Ctrl+C to stop.\n", hooksAddr)

	select {
	case <-ctx.Done():
		return nil
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("demo webhook receiver: %w", err)
	}
}

type organization struct {
	ID string `json:"id"`
}

type session struct {
	Organizations []organization `json:"organizations"`
}

type idResponse struct {
	ID string `json:"id"`
}

type keyResponse struct {
	Key string `json:"key"`
}

type action struct {
	Type   string         `json:"type"`
	Config map[string]any `json:"config"`
}

type workflowInput struct {
	Name      string   `json:"name"`
	EventName string   `json:"event_name"`
	Actions   []action `json:"actions"`
}

func webhook(url string) action {
	return action{Type: "webhook", Config: map[string]any{"url": url}}
}

func email(to, subject string) action {
	return action{Type: "email", Config: map[string]any{"to": to, "subject": subject}}
}

func seed(ctx context.Context, api *client, hooks string) error {
	_, status, err := call[json.RawMessage](ctx, api, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": demoEmail, "password": demoPassword, "organization_name": demoOrg,
	}, nil)
	if status == http.StatusConflict {
		fmt.Printf("%s already exists, so the demo data is already there. Run make reset for a fresh start.\n", demoEmail)
		return nil
	}
	if err != nil {
		return fmt.Errorf("register demo user: %w", err)
	}

	me, _, err := call[session](ctx, api, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": demoEmail, "password": demoPassword,
	}, nil)
	if err != nil {
		return fmt.Errorf("log in: %w", err)
	}
	if len(me.Organizations) == 0 {
		return errors.New("demo user has no organization")
	}
	org := "/api/v1/orgs/" + me.Organizations[0].ID
	fmt.Println("Created demo user and organization")

	key, _, err := call[keyResponse](ctx, api, http.MethodPost, org+"/api-keys", map[string]string{"name": "Storefront backend"}, nil)
	if err != nil {
		return fmt.Errorf("create api key: %w", err)
	}
	if _, _, err := call[keyResponse](ctx, api, http.MethodPost, org+"/api-keys", map[string]string{"name": "Old staging key"}, nil); err != nil {
		return fmt.Errorf("create api key: %w", err)
	}
	fmt.Println("Created API keys")

	if err := createWorkflows(ctx, api, org, hooks); err != nil {
		return err
	}
	fmt.Println("Created workflows")

	sent, err := sendEvents(ctx, api, key.Key)
	if err != nil {
		return err
	}
	fmt.Printf("Sent %d events through the API\n", sent)

	fmt.Print("Waiting for the worker to process them, including retries (about 40 seconds)")
	if err := waitForExecutions(ctx, api, org); err != nil {
		return err
	}
	fmt.Println(" done")
	return nil
}

func createWorkflows(ctx context.Context, api *client, org, hooks string) error {
	orders, _, err := call[idResponse](ctx, api, http.MethodPost, org+"/workflows", workflowInput{
		Name: "Order notifications", EventName: "order.created",
		Actions: []action{webhook(hooks + "/orders")},
	}, nil)
	if err != nil {
		return fmt.Errorf("create workflow: %w", err)
	}
	_, _, err = call[idResponse](ctx, api, http.MethodPut, org+"/workflows/"+orders.ID, workflowInput{
		Name: "Order notifications", EventName: "order.created",
		Actions: []action{webhook(hooks + "/orders"), email("ops@acme.test", "New order received")},
	}, nil)
	if err != nil {
		return fmt.Errorf("update workflow: %w", err)
	}

	inputs := []workflowInput{
		{Name: "Analytics sync", EventName: "order.created", Actions: []action{webhook(hooks + "/analytics")}},
		{Name: "Payment alerts", EventName: "payment.failed", Actions: []action{
			webhook(hooks + "/crm"), email("billing@acme.test", "Payment failed for an order"),
		}},
		{Name: "Shipping export", EventName: "order.shipped", Actions: []action{webhook(hooks + "/legacy-export")}},
		{Name: "Refund review", EventName: "refund.requested", Actions: []action{email("support@acme.test", "Refund requested")}},
	}
	var refundID string
	for _, input := range inputs {
		wf, _, err := call[idResponse](ctx, api, http.MethodPost, org+"/workflows", input, nil)
		if err != nil {
			return fmt.Errorf("create workflow %q: %w", input.Name, err)
		}
		refundID = wf.ID
	}

	_, _, err = call[idResponse](ctx, api, http.MethodPatch, org+"/workflows/"+refundID, map[string]bool{"enabled": false}, nil)
	if err != nil {
		return fmt.Errorf("disable workflow: %w", err)
	}
	return nil
}

type event struct {
	name           string
	idempotencyKey string
	payload        map[string]any
}

func demoEvents() []event {
	customers := []string{"maya@example.com", "arjun@example.com", "li@example.com", "sofia@example.com", "omar@example.com"}
	var list []event
	for i := range 12 {
		id := 1001 + i
		list = append(list, event{
			name:           "order.created",
			idempotencyKey: fmt.Sprintf("order-%d", id),
			payload: map[string]any{
				"order_id": id, "customer": customers[i%len(customers)],
				"total": 499 + i*137, "currency": "INR", "items": 1 + i%4,
			},
		})
	}
	list = append(list, list[0])
	for i := range 4 {
		list = append(list, event{
			name:    "payment.failed",
			payload: map[string]any{"order_id": 1001 + i*2, "reason": []string{"card_declined", "insufficient_funds"}[i%2], "amount": 899},
		})
	}
	for i := range 3 {
		list = append(list, event{
			name:    "order.shipped",
			payload: map[string]any{"order_id": 1001 + i, "carrier": "Delhivery", "tracking": fmt.Sprintf("DLV%07d", 4821+i)},
		})
	}
	for i := range 3 {
		list = append(list, event{name: "user.signed_up", payload: map[string]any{"user_id": 501 + i, "plan": "free"}})
	}
	list = append(list, event{name: "refund.requested", payload: map[string]any{"order_id": 1003, "amount": 773}})
	return list
}

func sendEvents(ctx context.Context, api *client, key string) (int, error) {
	list := demoEvents()
	for _, e := range list {
		headers := map[string]string{"Authorization": "Bearer " + key}
		if e.idempotencyKey != "" {
			headers["Idempotency-Key"] = e.idempotencyKey
		}
		_, _, err := call[json.RawMessage](ctx, api, http.MethodPost, "/api/v1/events", map[string]any{
			"event_name": e.name, "payload": e.payload,
		}, headers)
		if err != nil {
			return 0, fmt.Errorf("send %s event: %w", e.name, err)
		}
		time.Sleep(150 * time.Millisecond)
	}
	return len(list), nil
}

type executionList struct {
	Executions []idResponse `json:"executions"`
}

func waitForExecutions(ctx context.Context, api *client, org string) error {
	deadline := time.Now().Add(settleLimit)
	quiet := 0
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		fmt.Print(".")

		all, _, err := call[executionList](ctx, api, http.MethodGet, org+"/executions?limit=1", nil, nil)
		if err != nil {
			return fmt.Errorf("list executions: %w", err)
		}
		running, _, err := call[executionList](ctx, api, http.MethodGet, org+"/executions?status=running&limit=1", nil, nil)
		if err != nil {
			return fmt.Errorf("list executions: %w", err)
		}
		if len(all.Executions) > 0 && len(running.Executions) == 0 {
			quiet++
			if quiet == 2 {
				return nil
			}
		} else {
			quiet = 0
		}
	}
	return errors.New("executions did not finish in time; is make run-worker running?")
}

type client struct {
	base string
	http *http.Client
}

func newClient(base string) (*client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &client{base: base, http: &http.Client{Jar: jar, Timeout: 10 * time.Second}}, nil
}

func (c *client) ready(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("readyz returned %d", resp.StatusCode)
	}
	return nil
}

func call[T any](ctx context.Context, c *client, method, path string, body any, headers map[string]string) (T, int, error) {
	var result T

	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return result, 0, err
		}
		reader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return result, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return result, 0, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return result, resp.StatusCode, err
	}
	if resp.StatusCode >= 300 {
		return result, resp.StatusCode, fmt.Errorf("%s %s returned %d: %s", method, path, resp.StatusCode, bytes.TrimSpace(data))
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &result); err != nil {
			return result, resp.StatusCode, fmt.Errorf("decode %s response: %w", path, err)
		}
	}
	return result, resp.StatusCode, nil
}

type receiver struct {
	mu         sync.Mutex
	crmDown    bool
	seen       map[string]int
	deliveries int
	flaky      map[string]bool
}

func newReceiver() *receiver {
	return &receiver{crmDown: true, seen: map[string]int{}, flaky: map[string]bool{}}
}

func (r *receiver) setCRMDown(down bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.crmDown = down
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	_, _ = io.Copy(io.Discard, io.LimitReader(req.Body, 1<<20))
	w.WriteHeader(r.status(req.URL.Path, req.Header.Get("Eventra-Delivery-Id")))
}

func (r *receiver) status(path, delivery string) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	switch path {
	case "/orders":
		return http.StatusOK
	case "/analytics":
		if _, ok := r.seen[delivery]; !ok {
			r.deliveries++
			r.flaky[delivery] = r.deliveries%3 == 0
		}
		r.seen[delivery]++
		if r.flaky[delivery] && r.seen[delivery] <= 2 {
			return http.StatusServiceUnavailable
		}
		return http.StatusOK
	case "/crm":
		if r.crmDown {
			return http.StatusServiceUnavailable
		}
		return http.StatusOK
	default:
		return http.StatusNotFound
	}
}
