package drivers

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/miekg/dns"
)

type testClient struct {
	exchange func(context.Context, *dns.Msg) (*dns.Msg, error)
}

func (c testClient) Url() string { return "test://resolver" }
func (c testClient) Exchange(ctx context.Context, q *dns.Msg) (*dns.Msg, error) {
	return c.exchange(ctx, q)
}
func answeringClient() testClient {
	return testClient{func(_ context.Context, q *dns.Msg) (*dns.Msg, error) {
		a := new(dns.Msg).SetReply(q)
		a.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: q.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP("192.0.2.1")}}
		return a, nil
	}}
}

func TestHTTPProtocolRoundTrips(t *testing.T) {
	for _, kind := range []string{"google", "rfc8484", "dnspod"} {
		t.Run(kind, func(t *testing.T) {
			var handler http.Handler
			switch kind {
			case "google":
				handler = NewGoogleHandler(answeringClient(), "")
			case "rfc8484":
				handler = NewRfc8484Handler(answeringClient(), "")
			case "dnspod":
				handler = NewDnsPodHandler(answeringClient(), "")
			}
			server := httptest.NewServer(handler)
			defer server.Close()
			var cli Client
			switch kind {
			case "google":
				c := NewGoogleClient(server.URL, []byte(`{"Timeout":1000}`))
				defer c.transport.CloseIdleConnections()
				cli = c
			case "rfc8484":
				c := NewRfc8484Client(server.URL, []byte(`{"Timeout":1000}`))
				defer c.transport.CloseIdleConnections()
				cli = c
			case "dnspod":
				c := NewDnsPodClient(server.URL, []byte(`{}`))
				defer c.transport.CloseIdleConnections()
				cli = c
			}
			if cli.Url() != server.URL {
				t.Fatal("URL lost")
			}
			quiz := new(dns.Msg).SetQuestion("example.", dns.TypeA)
			AppendEdns0Subnet(quiz, net.ParseIP("192.0.2.0"), 24)
			ans, err := cli.Exchange(context.Background(), quiz)
			if err != nil {
				t.Fatal(err)
			}
			if ans.Id != quiz.Id || len(ans.Answer) != 1 {
				t.Fatalf("bad answer: %v", ans)
			}
			a := ans.Answer[0].(*dns.A)
			if a.A.String() != "192.0.2.1" || a.Hdr.Ttl != 60 {
				t.Fatalf("bad A: %v", a)
			}
		})
	}
}

func TestHTTPHandlers(t *testing.T) {
	quiz := new(dns.Msg).SetQuestion("example.", dns.TypeA)
	wire, err := quiz.Pack()
	if err != nil {
		t.Fatal(err)
	}
	failed := testClient{func(context.Context, *dns.Msg) (*dns.Msg, error) { return nil, errors.New("upstream failed") }}
	cases := []struct {
		name           string
		handler        http.Handler
		method, target string
		body           []byte
		status         int
		contains       string
	}{
		{"google binary", NewGoogleHandler(answeringClient(), ""), "GET", "/?name=example.&ct=application/dns-message", nil, 200, ""},
		{"google defaults", NewGoogleHandler(answeringClient(), ""), "GET", "/?name=example.&type=unknown&do=1", nil, 200, "192.0.2.1"},
		{"google ecs invalid", NewGoogleHandler(answeringClient(), ""), "GET", "/?edns_client_subnet=invalid", nil, 400, ""},
		{"google upstream", NewGoogleHandler(failed, ""), "GET", "/?name=example.", nil, 502, ""},
		{"rfc get", NewRfc8484Handler(answeringClient(), ""), "GET", "/?dns=" + url.QueryEscape(base64.StdEncoding.EncodeToString(wire)), nil, 200, ""},
		{"rfc invalid base64", NewRfc8484Handler(answeringClient(), ""), "GET", "/?dns=!", nil, 400, ""},
		{"rfc invalid wire", NewRfc8484Handler(answeringClient(), ""), "POST", "/", []byte("bad"), 400, ""},
		{"rfc method", NewRfc8484Handler(answeringClient(), ""), "PUT", "/", nil, 400, ""},
		{"rfc upstream", NewRfc8484Handler(failed, ""), "POST", "/", wire, 502, ""},
		{"dnspod no ttl", NewDnsPodHandler(answeringClient(), ""), "GET", "/?dn=example.", nil, 200, "192.0.2.1"},
		{"dnspod ecs invalid", NewDnsPodHandler(answeringClient(), ""), "GET", "/?ip=invalid", nil, 400, ""},
		{"dnspod upstream", NewDnsPodHandler(failed, ""), "GET", "/?dn=example.", nil, 502, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			tc.handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, bytes.NewReader(tc.body)))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatalf("response %d: %s", w.Code, w.Body.String())
			}
			if tc.status == 200 && tc.contains == "" {
				a := new(dns.Msg)
				if err := a.Unpack(w.Body.Bytes()); err != nil || len(a.Answer) != 1 {
					t.Fatalf("invalid DNS reply: %v", err)
				}
			}
		})
	}
}

func TestHTTPClientFailures(t *testing.T) {
	for _, kind := range []string{"google", "rfc8484", "dnspod"} {
		for _, status := range []int{503, 200} {
			t.Run(kind+http.StatusText(status), func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); io.WriteString(w, "invalid,ttl") }))
				defer srv.Close()
				var c Client
				switch kind {
				case "google":
					v := NewGoogleClient(srv.URL, nil)
					defer v.transport.CloseIdleConnections()
					c = v
				case "rfc8484":
					v := NewRfc8484Client(srv.URL, nil)
					defer v.transport.CloseIdleConnections()
					c = v
				case "dnspod":
					v := NewDnsPodClient(srv.URL, nil)
					defer v.transport.CloseIdleConnections()
					c = v
				}
				q := new(dns.Msg).SetQuestion("example.", dns.TypeA)
				if _, err := c.Exchange(context.Background(), q); err == nil {
					t.Fatal("bad response accepted")
				}
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				if _, err := c.Exchange(ctx, q); err == nil {
					t.Fatal("canceled query succeeded")
				}
			})
		}
	}
	c := NewDnsPodClient("http://unused", nil)
	if _, err := c.Exchange(context.Background(), new(dns.Msg).SetQuestion("example.", dns.TypeAAAA)); !errors.Is(err, ErrBadQtype) {
		t.Fatalf("AAAA: %v", err)
	}
}
