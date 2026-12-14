package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

type refundTransport func(*http.Request) (*http.Response, error)

func (fn refundTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// Exercise both admin routes and the signed webhook with an in-memory Stripe
// transport. Stripe accepts the request but the first response never arrives.
func TestPortalRefunds(t *testing.T) {
	for _, kind := range []string{"dues", "kit"} {
		t.Run(kind, func(t *testing.T) {
			a, h, _ := testApp(t)
			_, board, pres := adminLevels(t, a)
			a.cfg.StripeSecretKey, a.cfg.StripeWebhookSecret = "sk_test_abc", "whsec_refund"
			const session = "cs_test_one"
			const intent = "pi_one"
			now := time.Now()
			year := now.In(clubTZ).Year()
			m, _, err := a.store.Join(memberDetails{Name: "Test Member", Plan: "individual", Email: "buyer@example.com"}, year)
			if err != nil {
				t.Fatal(err)
			}
			path := "/admin/treasurer/payments"
			if kind == "dues" {
				_, _, err = a.store.RecordStripe(StripePayment{Session: session, Member: m.ID, Intent: intent, Mode: "test", Cents: 3500, Fee: 132, Sub: "sub_one"}, nil)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				path = "/admin/kit"
				a.store.d.Kit.Orders = append(a.store.d.Kit.Orders, &KitOrder{ID: 100, Member: m.ID, Name: m.Name, Round: a.store.d.Kit.Round, Lines: []KitLine{{Name: "Jersey", Qty: 1, Each: 3300}}})
				_, err = a.store.PayKitOrder(100, m.ID, KitCard{Session: session, Intent: intent, Credit: 3300, Cents: 3500, Fee: 132, Mode: "test"}, now)
				if err != nil {
					t.Fatal(err)
				}
			}
			var remote []stripeRefund
			posts := 0
			old := stripeHTTP
			stripeHTTP = &http.Client{Transport: refundTransport(func(r *http.Request) (*http.Response, error) {
				var obj any
				switch {
				case r.Method == "POST" && r.URL.Path == "/v1/refunds":
					posts++
					if r.Header.Get("Idempotency-Key") == "" || r.FormValue("payment_intent") != intent || r.FormValue("amount") != "3500" || r.FormValue("metadata[paxvelo_session]") != session {
						t.Fatal("incorrect Stripe refund request")
					}
					remote = []stripeRefund{{ID: "re_one", Intent: intent, Status: "pending", Amount: 3500, Currency: "usd", Metadata: map[string]string{"paxvelo_session": session}}}
					return nil, errors.New("response lost")
				case r.Method == "GET" && r.URL.Path == "/v1/refunds":
					if r.URL.Query().Get("payment_intent") != intent {
						t.Fatal("wrong refund lookup")
					}
					obj = map[string]any{"data": remote}
				case r.Method == "GET" && r.URL.Path == "/v1/refunds/re_one":
					obj = remote[0]
				default:
					t.Fatalf("unexpected Stripe request %s", r.URL)
				}
				data, _ := json.Marshal(obj)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data))), Header: make(http.Header)}, nil
			})}
			t.Cleanup(func() { stripeHTTP = old })
			post := func(c *http.Cookie) string {
				ct, body := form(url.Values{"session": {session}, "amount": {"1"}, "intent": {"pi_wrong"}})
				return do(t, h, c, "POST", "/admin/treasurer/payments/refund", ct, body).Header().Get("Location")
			}
			for _, c := range []*http.Cookie{board, pres} {
				page := do(t, h, c, "GET", path, "", nil)
				if got := strings.Contains(page.Body.String(), "Refund $35.00"); got != (c == pres) {
					t.Fatalf("refund control for officer=%v: %v, status %d", c == pres, got, page.Code)
				}
			}
			post(board)
			if posts != 0 {
				t.Fatal("board member issued a refund")
			}
			if loc := post(pres); !strings.Contains(loc, "err=refund") {
				t.Fatalf("lost response: %s", loc)
			}
			if loc := post(pres); strings.Contains(loc, "err=") {
				t.Fatalf("recovery: %s", loc)
			}
			check := func(status string, paid bool) {
				t.Helper()
				if kind == "kit" {
					o, _ := a.store.KitOrderFor(m.ID)
					if o.Cards[0].Refund.Status != status || o.Paid() != paid || (o.Due() == 0) != paid {
						t.Fatalf("kit refund state: %+v", o)
					}
				} else {
					p := a.store.StripePayments()[0]
					member, _ := a.store.MemberByID(m.ID)
					if p.Refund.Status != status || member.PaidFor(p.Year) != paid || member.StripeSub != "sub_one" {
						t.Fatalf("dues refund state: %+v, years=%v", p, member.PaidYears)
					}
				}
			}
			check("pending", true)
			remote[0].Status = "succeeded"
			body := `{"type":"refund.updated","data":{"object":{"object":"refund","id":"re_one","metadata":{"paxvelo_session":"cs_test_one"}}}}`
			block := a.store.path + ".tmp"
			if err := os.Mkdir(block, 0700); err != nil {
				t.Fatal(err)
			}
			if w := webhook(t, h, body, signStripe(body, a.cfg.StripeWebhookSecret, time.Now())); w.Code != 500 {
				t.Fatalf("save failure: %d", w.Code)
			}
			check("pending", true)
			if err := os.Remove(block); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if w := webhook(t, h, body, signStripe(body, a.cfg.StripeWebhookSecret, time.Now())); w.Code != 200 {
					t.Fatalf("webhook: %d", w.Code)
				}
			}
			check("succeeded", false)
			if kind == "dues" {
				sum := a.duesIncome(year, "9999-12-31")
				if sum.Total != 0 || sum.Fees != 132 {
					t.Fatalf("refunded dues report: %+v", sum)
				}
			}
			post(pres)
			if posts != 1 {
				t.Fatalf("%d refund requests", posts)
			}
			reopened, err := openStore(a.cfg.DataDir)
			if err != nil {
				t.Fatal(err)
			}
			target, ok := reopened.refundTarget(session)
			if !ok || !target.refund.Completed() || target.refund.By == "" {
				t.Fatal("refund was not persisted")
			}
			remote[0].Status = "failed"
			webhook(t, h, body, signStripe(body, a.cfg.StripeWebhookSecret, time.Now()))
			check("failed", true)
		})
	}
}
