package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/paras1105tyagi/eventra/backend/internal/auth"
)

const (
	demoPassword         = "demo-password-123"
	adminEmail           = "admin@eventra.dev"
	defaultAdminPassword = "admin-password-123"
	minAdminPassword     = 12
	settleLimit          = 3 * time.Minute
	minRate              = 500 * time.Millisecond
	liveKeyName          = "Live demo traffic"
)

func main() {
	var opts options
	flag.StringVar(&opts.apiURL, "api", "http://localhost:8080", "Eventra API base URL")
	flag.StringVar(&opts.hooksAddr, "hooks", "127.0.0.1:9090", "address the demo webhook receiver listens on")
	flag.StringVar(&opts.hooksURL, "hooks-url", "", "base URL the worker uses to reach the demo webhooks (default http://<hooks>)")
	flag.BoolVar(&opts.live, "live", true, "keep sending live events so the dashboards update")
	flag.DurationVar(&opts.rate, "rate", 2*time.Second, "time between live events, for example 2s or 30s")
	flag.Parse()

	if opts.hooksURL == "" {
		opts.hooksURL = "http://" + opts.hooksAddr
	}
	if opts.rate < minRate {
		fmt.Fprintln(os.Stderr, "seed error: -rate must be at least", minRate)
		os.Exit(2)
	}

	password, err := adminPassword(os.Getenv("APP_ENV"), os.Getenv("SEED_ADMIN_PASSWORD"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "seed error:", err)
		os.Exit(2)
	}
	opts.adminPassword = password

	if err := run(opts); err != nil {
		fmt.Fprintln(os.Stderr, "seed error:", err)
		os.Exit(1)
	}
}

type options struct {
	apiURL        string
	hooksAddr     string
	hooksURL      string
	live          bool
	rate          time.Duration
	adminPassword string
}

func adminPassword(appEnv, configured string) (string, error) {
	if appEnv != "production" {
		if configured == "" {
			return defaultAdminPassword, nil
		}
		return configured, nil
	}
	if configured == defaultAdminPassword || len(configured) < minAdminPassword {
		return "", fmt.Errorf("SEED_ADMIN_PASSWORD must be set to a private password of at least %d characters in production", minAdminPassword)
	}
	return configured, nil
}

func run(opts options) error {
	apiURL, hooksAddr := opts.apiURL, opts.hooksAddr
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listener, err := net.Listen("tcp", hooksAddr)
	if err != nil {
		return fmt.Errorf("demo webhook receiver cannot listen on %s (is another seed still running?): %w", hooksAddr, err)
	}
	receiver := newReceiver()
	server := &http.Server{Handler: receiver, ReadHeaderTimeout: 5 * time.Second}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()
	defer server.Close()

	probe := newClient(apiURL)
	if err := probe.ready(ctx); err != nil {
		return fmt.Errorf("the API is not reachable at %s (run make run-api and make run-worker first): %w", apiURL, err)
	}

	if err := createAdmin(ctx, os.Getenv("DATABASE_URL"), opts.adminPassword); err != nil {
		return err
	}
	fmt.Printf("Platform admin ready: %s\n", adminEmail)

	admin := newClient(apiURL)
	if _, _, err := call[json.RawMessage](ctx, admin, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": adminEmail, "password": opts.adminPassword,
	}, nil); err != nil {
		return fmt.Errorf("log in as platform admin: %w", err)
	}
	before, err := platformTotals(ctx, admin)
	if err != nil {
		return err
	}

	hooks := strings.TrimRight(opts.hooksURL, "/")
	var tenants []tenant
	sentEvents := false
	for _, c := range companies(hooks) {
		t, sent, err := setupCompany(ctx, apiURL, c)
		if err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
		tenants = append(tenants, t)
		sentEvents = sentEvents || sent
	}

	if sentEvents {
		fmt.Print("Waiting for the worker to process every event, including retries (about 40 seconds)")
		if err := waitForExecutions(ctx, admin, before.Executions); err != nil {
			return err
		}
		fmt.Println(" done")
	}
	receiver.setCRMDown(false)

	if opts.live {
		go sendLiveTraffic(ctx, apiURL, tenants, opts.rate)
	}

	printSummary(opts)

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

func printSummary(opts options) {
	fmt.Println()
	fmt.Println("Demo data is ready.")
	shownPassword := "the SEED_ADMIN_PASSWORD you set"
	if opts.adminPassword == defaultAdminPassword {
		shownPassword = defaultAdminPassword
	}
	fmt.Println("  Dashboard:  http://localhost:5173")
	fmt.Printf("  Admin:      %s / %s (sees every company)\n", adminEmail, shownPassword)
	fmt.Println("  Companies:  each owner below logs in with", demoPassword)
	for _, c := range companies("") {
		fmt.Printf("              %-26s %s\n", c.email, c.name)
	}
	fmt.Println("  Emails:     http://localhost:8025")
	fmt.Println("  Database:   http://localhost:8081")
	fmt.Println()
	fmt.Println("The CRM webhook is back online now: as demo@eventra.dev, open a failed \"Payment alerts\"")
	fmt.Println("execution and click \"Retry failed actions\" to show a manual retry succeeding.")
	if opts.live {
		fmt.Println("Sending one live event every", opts.rate, "so the charts keep moving.")
	}
	fmt.Printf("Keeping the demo webhook receiver running on %s. Press Ctrl+C to stop.\n", opts.hooksAddr)
}

func createAdmin(ctx context.Context, databaseURL, password string) error {
	if databaseURL == "" {
		return errors.New("DATABASE_URL is not set; run the seed with make seed so it reads .env")
	}
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Close(ctx)

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	var id string
	err = conn.QueryRow(ctx, `
		INSERT INTO users (email, password_hash, is_platform_admin)
		VALUES ($1, $2, true)
		ON CONFLICT (email) DO UPDATE SET password_hash = EXCLUDED.password_hash
		WHERE users.is_platform_admin
		RETURNING id`,
		adminEmail, hash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s already exists as a normal account, so the seed will not make it an admin; run make reset for a clean database", adminEmail)
	}
	if err != nil {
		return fmt.Errorf("create platform admin: %w", err)
	}
	return nil
}

type behavior int

const (
	healthy behavior = iota
	flaky
	crm
	outage
	missing
)

type company struct {
	email     string
	name      string
	keyNames  []string
	workflows []workflowSpec
	events    []event
}

type workflowSpec struct {
	input    workflowInput
	update   *workflowInput
	disabled bool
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

type event struct {
	name           string
	idempotencyKey string
	payload        map[string]any
}

var routes = map[string]behavior{
	"/acme/orders":            healthy,
	"/acme/analytics":         flaky,
	"/acme/crm":               crm,
	"/acme/legacy-export":     missing,
	"/zenpay/ledger":          healthy,
	"/zenpay/risk":            flaky,
	"/zenpay/disputes":        outage,
	"/trackfast/tracking":     healthy,
	"/trackfast/partner-sync": flaky,
	"/medibook/calendar":      healthy,
	"/learnly/crm":            healthy,
	"/learnly/certificates":   missing,
	"/streamline/billing":     outage,
	"/streamline/analytics":   healthy,
}

func webhook(target string) action {
	return action{Type: "webhook", Config: map[string]any{"url": target}}
}

func email(to, subject string) action {
	return action{Type: "email", Config: map[string]any{"to": to, "subject": subject}}
}

func repeat(n int, name string, payload func(i int) map[string]any) []event {
	list := make([]event, 0, n)
	for i := range n {
		list = append(list, event{name: name, payload: payload(i)})
	}
	return list
}

func companies(hooks string) []company {
	return []company{
		acme(hooks),
		{
			email: "owner@zenpay.test", name: "Zenpay Payments", keyNames: []string{"Payments API"},
			workflows: []workflowSpec{
				{input: workflowInput{Name: "Ledger sync", EventName: "payment.succeeded", Actions: []action{webhook(hooks + "/zenpay/ledger")}}},
				{input: workflowInput{Name: "Risk review", EventName: "payment.failed", Actions: []action{
					webhook(hooks + "/zenpay/risk"), email("risk@zenpay.test", "Payment failed"),
				}}},
				{input: workflowInput{Name: "Dispute desk", EventName: "chargeback.opened", Actions: []action{webhook(hooks + "/zenpay/disputes")}}},
			},
			events: concat(
				repeat(22, "payment.succeeded", func(i int) map[string]any {
					return map[string]any{"payment_id": fmt.Sprintf("pay_%04d", 3100+i), "amount": 250 + i*90, "currency": "INR"}
				}),
				repeat(6, "payment.failed", func(i int) map[string]any {
					return map[string]any{"payment_id": fmt.Sprintf("pay_%04d", 3200+i), "reason": "card_declined"}
				}),
				repeat(2, "chargeback.opened", func(i int) map[string]any {
					return map[string]any{"payment_id": fmt.Sprintf("pay_%04d", 3105+i), "amount": 1200}
				}),
			),
		},
		{
			email: "owner@trackfast.test", name: "Trackfast Logistics", keyNames: []string{"Warehouse system", "Driver app"},
			workflows: []workflowSpec{
				{input: workflowInput{Name: "Customer tracking", EventName: "shipment.created", Actions: []action{
					webhook(hooks + "/trackfast/tracking"), webhook(hooks + "/trackfast/partner-sync"),
				}}},
				{input: workflowInput{Name: "Delay alerts", EventName: "shipment.delayed", Actions: []action{email("ops@trackfast.test", "Shipment delayed")}}},
			},
			events: concat(
				repeat(18, "shipment.created", func(i int) map[string]any {
					return map[string]any{"shipment_id": fmt.Sprintf("TF%06d", 77000+i), "city": []string{"Pune", "Delhi", "Bengaluru"}[i%3]}
				}),
				repeat(4, "shipment.delayed", func(i int) map[string]any {
					return map[string]any{"shipment_id": fmt.Sprintf("TF%06d", 77002+i*3), "hours": 6 + i}
				}),
			),
		},
		{
			email: "owner@medibook.test", name: "Medibook Clinics", keyNames: []string{"Booking app"},
			workflows: []workflowSpec{
				{input: workflowInput{Name: "Appointment confirmation", EventName: "appointment.booked", Actions: []action{
					webhook(hooks + "/medibook/calendar"), email("frontdesk@medibook.test", "New appointment booked"),
				}}},
			},
			events: repeat(12, "appointment.booked", func(i int) map[string]any {
				return map[string]any{"appointment_id": 9000 + i, "doctor": []string{"Dr. Rao", "Dr. Iyer"}[i%2]}
			}),
		},
		{
			email: "owner@learnly.test", name: "Learnly", keyNames: []string{"Course platform"},
			workflows: []workflowSpec{
				{input: workflowInput{Name: "Enrollment sync", EventName: "course.enrolled", Actions: []action{webhook(hooks + "/learnly/crm")}}},
				{input: workflowInput{Name: "Certificate export", EventName: "course.completed", Actions: []action{webhook(hooks + "/learnly/certificates")}}},
			},
			events: concat(
				repeat(10, "course.enrolled", func(i int) map[string]any {
					return map[string]any{"student_id": 400 + i, "course": "Go for beginners"}
				}),
				repeat(3, "course.completed", func(i int) map[string]any {
					return map[string]any{"student_id": 400 + i, "score": 82 + i*5}
				}),
			),
		},
		{
			email: "owner@streamline.test", name: "Streamline Media", keyNames: []string{"Subscriptions"},
			workflows: []workflowSpec{
				{input: workflowInput{Name: "Billing sync", EventName: "subscription.renewed", Actions: []action{webhook(hooks + "/streamline/billing")}}},
				{input: workflowInput{Name: "Watch analytics", EventName: "video.watched", Actions: []action{webhook(hooks + "/streamline/analytics")}}},
			},
			events: concat(
				repeat(3, "subscription.renewed", func(i int) map[string]any {
					return map[string]any{"subscription_id": fmt.Sprintf("sub_%03d", 10+i), "plan": "premium"}
				}),
				repeat(4, "video.watched", func(i int) map[string]any {
					return map[string]any{"video_id": 120 + i, "minutes": 12 + i*7}
				}),
			),
		},
	}
}

func acme(hooks string) company {
	customers := []string{"maya@example.com", "arjun@example.com", "li@example.com", "sofia@example.com", "omar@example.com"}
	var events []event
	for i := range 12 {
		id := 1001 + i
		events = append(events, event{
			name:           "order.created",
			idempotencyKey: fmt.Sprintf("order-%d", id),
			payload: map[string]any{
				"order_id": id, "customer": customers[i%len(customers)],
				"total": 499 + i*137, "currency": "INR", "items": 1 + i%4,
			},
		})
	}
	events = append(events, events[0])
	events = concat(events,
		repeat(4, "payment.failed", func(i int) map[string]any {
			return map[string]any{"order_id": 1001 + i*2, "reason": []string{"card_declined", "insufficient_funds"}[i%2], "amount": 899}
		}),
		repeat(3, "order.shipped", func(i int) map[string]any {
			return map[string]any{"order_id": 1001 + i, "carrier": "Delhivery", "tracking": fmt.Sprintf("DLV%07d", 4821+i)}
		}),
		repeat(3, "user.signed_up", func(i int) map[string]any {
			return map[string]any{"user_id": 501 + i, "plan": "free"}
		}),
		[]event{{name: "refund.requested", payload: map[string]any{"order_id": 1003, "amount": 773}}},
	)

	return company{
		email: "demo@eventra.dev", name: "Acme Shop", keyNames: []string{"Storefront backend", "Old staging key"},
		workflows: []workflowSpec{
			{
				input: workflowInput{Name: "Order notifications", EventName: "order.created", Actions: []action{webhook(hooks + "/acme/orders")}},
				update: &workflowInput{Name: "Order notifications", EventName: "order.created", Actions: []action{
					webhook(hooks + "/acme/orders"), email("ops@acme.test", "New order received"),
				}},
			},
			{input: workflowInput{Name: "Analytics sync", EventName: "order.created", Actions: []action{webhook(hooks + "/acme/analytics")}}},
			{input: workflowInput{Name: "Payment alerts", EventName: "payment.failed", Actions: []action{
				webhook(hooks + "/acme/crm"), email("billing@acme.test", "Payment failed for an order"),
			}}},
			{input: workflowInput{Name: "Shipping export", EventName: "order.shipped", Actions: []action{webhook(hooks + "/acme/legacy-export")}}},
			{input: workflowInput{Name: "Refund review", EventName: "refund.requested", Actions: []action{
				email("support@acme.test", "Refund requested"),
			}}, disabled: true},
		},
		events: events,
	}
}

func concat(lists ...[]event) []event {
	var all []event
	for _, l := range lists {
		all = append(all, l...)
	}
	return all
}

type tenant struct {
	name   string
	key    string
	events []event
}

type session struct {
	Organizations []struct {
		ID string `json:"id"`
	} `json:"organizations"`
}

type idResponse struct {
	ID string `json:"id"`
}

type keyResponse struct {
	Key string `json:"key"`
}

type apiKeyList struct {
	APIKeys []struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		RevokedAt *string `json:"revoked_at"`
	} `json:"api_keys"`
}

type workflowList struct {
	Workflows []struct {
		Name string `json:"name"`
	} `json:"workflows"`
}

type eventList struct {
	Events []json.RawMessage `json:"events"`
}

func setupCompany(ctx context.Context, apiURL string, c company) (tenant, bool, error) {
	api := newClient(apiURL)

	_, status, err := call[json.RawMessage](ctx, api, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": c.email, "password": demoPassword, "organization_name": c.name,
	}, nil)
	if err != nil && status != http.StatusConflict {
		return tenant{}, false, fmt.Errorf("register: %w", err)
	}

	me, _, err := call[session](ctx, api, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email": c.email, "password": demoPassword,
	}, nil)
	if err != nil {
		return tenant{}, false, fmt.Errorf("log in: %w", err)
	}
	if len(me.Organizations) == 0 {
		return tenant{}, false, errors.New("owner has no organization")
	}
	org := "/api/v1/orgs/" + me.Organizations[0].ID

	key, keysCreated, err := ensureKeys(ctx, api, org, c.keyNames)
	if err != nil {
		return tenant{}, false, err
	}
	workflowsCreated, err := ensureWorkflows(ctx, api, org, c.workflows)
	if err != nil {
		return tenant{}, false, err
	}

	existing, _, err := call[eventList](ctx, api, http.MethodGet, org+"/events?limit=1", nil, nil)
	if err != nil {
		return tenant{}, false, fmt.Errorf("list events: %w", err)
	}
	sent := 0
	if len(existing.Events) == 0 {
		for _, e := range c.events {
			if err := sendEvent(ctx, api, key, e); err != nil {
				return tenant{}, false, err
			}
			sent++
			select {
			case <-ctx.Done():
				return tenant{}, false, ctx.Err()
			case <-time.After(40 * time.Millisecond):
			}
		}
	}

	created := keysCreated || workflowsCreated > 0 || sent > 0
	if created {
		fmt.Printf("%-20s %d workflows created, %d events sent\n", c.name, workflowsCreated, sent)
	} else {
		fmt.Printf("%-20s already seeded\n", c.name)
	}
	return tenant{name: c.name, key: key, events: c.events}, sent > 0, nil
}

func ensureKeys(ctx context.Context, api *client, org string, names []string) (string, bool, error) {
	list, _, err := call[apiKeyList](ctx, api, http.MethodGet, org+"/api-keys", nil, nil)
	if err != nil {
		return "", false, fmt.Errorf("list api keys: %w", err)
	}
	active := map[string]bool{}
	for _, k := range list.APIKeys {
		if k.RevokedAt != nil {
			continue
		}
		if k.Name == liveKeyName {
			if _, _, err := call[json.RawMessage](ctx, api, http.MethodDelete, org+"/api-keys/"+k.ID, nil, nil); err != nil {
				return "", false, fmt.Errorf("revoke old live key: %w", err)
			}
			continue
		}
		active[k.Name] = true
	}

	var first string
	for _, name := range names {
		if active[name] {
			continue
		}
		key, _, err := call[keyResponse](ctx, api, http.MethodPost, org+"/api-keys", map[string]string{"name": name}, nil)
		if err != nil {
			return "", false, fmt.Errorf("create api key: %w", err)
		}
		if first == "" {
			first = key.Key
		}
	}
	if first != "" {
		return first, true, nil
	}

	live, _, err := call[keyResponse](ctx, api, http.MethodPost, org+"/api-keys", map[string]string{"name": liveKeyName}, nil)
	if err != nil {
		return "", false, fmt.Errorf("create api key: %w", err)
	}
	return live.Key, false, nil
}

func ensureWorkflows(ctx context.Context, api *client, org string, specs []workflowSpec) (int, error) {
	list, _, err := call[workflowList](ctx, api, http.MethodGet, org+"/workflows", nil, nil)
	if err != nil {
		return 0, fmt.Errorf("list workflows: %w", err)
	}
	existing := map[string]bool{}
	for _, w := range list.Workflows {
		existing[w.Name] = true
	}

	created := 0
	for _, spec := range specs {
		if existing[spec.input.Name] {
			continue
		}
		wf, _, err := call[idResponse](ctx, api, http.MethodPost, org+"/workflows", spec.input, nil)
		if err != nil {
			return created, fmt.Errorf("create workflow %q: %w", spec.input.Name, err)
		}
		if spec.update != nil {
			if _, _, err := call[idResponse](ctx, api, http.MethodPut, org+"/workflows/"+wf.ID, spec.update, nil); err != nil {
				return created, fmt.Errorf("update workflow %q: %w", spec.input.Name, err)
			}
		}
		if spec.disabled {
			if _, _, err := call[idResponse](ctx, api, http.MethodPatch, org+"/workflows/"+wf.ID, map[string]bool{"enabled": false}, nil); err != nil {
				return created, fmt.Errorf("disable workflow %q: %w", spec.input.Name, err)
			}
		}
		created++
	}
	return created, nil
}

func sendEvent(ctx context.Context, api *client, key string, e event) error {
	headers := map[string]string{"Authorization": "Bearer " + key}
	if e.idempotencyKey != "" {
		headers["Idempotency-Key"] = e.idempotencyKey
	}
	_, _, err := call[json.RawMessage](ctx, api, http.MethodPost, "/api/v1/events", map[string]any{
		"event_name": e.name, "payload": e.payload,
	}, headers)
	if err != nil {
		return fmt.Errorf("send %s event: %w", e.name, err)
	}
	return nil
}

func sendLiveTraffic(ctx context.Context, apiURL string, tenants []tenant, rate time.Duration) {
	api := newClient(apiURL)
	ticker := time.NewTicker(rate)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		t := tenants[rand.IntN(len(tenants))]
		e := t.events[rand.IntN(len(t.events))]
		e.idempotencyKey = ""
		if err := sendEvent(ctx, api, t.key, e); err != nil && ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "live traffic for %s: %v\n", t.name, err)
		}
	}
}

type platformStats struct {
	Totals struct {
		Executions int64 `json:"executions"`
		Running    int64 `json:"running"`
	} `json:"totals"`
}

type totals struct {
	Executions int64
	Running    int64
}

func platformTotals(ctx context.Context, admin *client) (totals, error) {
	stats, _, err := call[platformStats](ctx, admin, http.MethodGet, "/api/v1/admin/stats?range=7d", nil, nil)
	if err != nil {
		return totals{}, fmt.Errorf("read platform stats: %w", err)
	}
	return totals{Executions: stats.Totals.Executions, Running: stats.Totals.Running}, nil
}

func waitForExecutions(ctx context.Context, admin *client, before int64) error {
	deadline := time.Now().Add(settleLimit)
	quiet := 0
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		fmt.Print(".")

		now, err := platformTotals(ctx, admin)
		if err != nil {
			return err
		}
		if now.Executions > before && now.Running == 0 {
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

type sessionJar struct {
	mu      sync.Mutex
	cookies []*http.Cookie
}

func (j *sessionJar) SetCookies(_ *url.URL, cookies []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cookies = cookies
}

func (j *sessionJar) Cookies(_ *url.URL) []*http.Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.cookies
}

func newClient(base string) *client {
	return &client{base: base, http: &http.Client{
		Jar:     &sessionJar{},
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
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

	b, ok := routes[path]
	if !ok {
		return http.StatusNotFound
	}
	switch b {
	case healthy:
		return http.StatusOK
	case flaky:
		if _, ok := r.seen[delivery]; !ok {
			r.deliveries++
			r.flaky[delivery] = r.deliveries%3 == 0
		}
		r.seen[delivery]++
		if r.flaky[delivery] && r.seen[delivery] <= 2 {
			return http.StatusServiceUnavailable
		}
		return http.StatusOK
	case crm:
		if r.crmDown {
			return http.StatusServiceUnavailable
		}
		return http.StatusOK
	case outage:
		return http.StatusServiceUnavailable
	default:
		return http.StatusNotFound
	}
}
