package drivers

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/miekg/dns"
)

func TestDriverAndPortSelection(t *testing.T) {
	for _, tc := range []struct{ url, driver, host string }{
		{"udp://localhost", "dns", "localhost:53"}, {"tcp://localhost", "dns", "localhost:53"}, {"tcp-tls://localhost", "dns", "localhost:853"},
		{"udp://localhost:5353", "dns", "localhost:5353"}, {"https://localhost/resolve", "google", "localhost"}, {"https://localhost/dns-query", "rfc8484", "localhost"}, {"http://localhost/d", "dnspod", "localhost"}, {"https://localhost/", "doh", "localhost"},
	} {
		t.Run(tc.url, func(t *testing.T) {
			got, err := GuessDriver(tc.url)
			if err != nil || got != tc.driver {
				t.Fatalf("driver %q: %v", got, err)
			}
			u, err := url.Parse(tc.url)
			if err != nil {
				t.Fatal(err)
			}
			GuessPort(u)
			if u.Host != tc.host {
				t.Fatalf("host: %s", u.Host)
			}
		})
	}
	for _, u := range []string{"ftp://host", "%"} {
		if _, err := GuessDriver(u); err == nil {
			t.Fatal("bad URL accepted")
		}
	}
}

func TestSubnet(t *testing.T) {
	for _, tc := range []struct {
		input  string
		mask   uint8
		family uint16
	}{
		{"192.0.2.1/24", 24, 1}, {"192.0.2.1", 32, 1}, {"2001:db8::1/64", 64, 2}, {"2001:db8::1", 128, 2},
	} {
		t.Run(tc.input, func(t *testing.T) {
			ip, mask, err := ParseSubnet(tc.input)
			if err != nil || mask != tc.mask {
				t.Fatalf("parse: %v/%d: %v", ip, mask, err)
			}
			q := new(dns.Msg)
			q.SetEdns0(4096, false)
			q.IsEdns0().Option = append(q.IsEdns0().Option, &dns.EDNS0_PADDING{})
			if clientSubnet(q) != nil {
				t.Fatal("unexpected subnet")
			}
			AppendEdns0Subnet(q, ip, mask)
			e := clientSubnet(q)
			if e == nil || e.Family != tc.family || !e.Address.Equal(ip) || e.SourceNetmask != mask {
				t.Fatalf("bad subnet: %v", e)
			}
		})
	}
	if _, _, err := ParseSubnet("invalid"); !errors.Is(err, ErrParseSubnet) {
		t.Fatalf("got %v", err)
	}
	if clientSubnet(new(dns.Msg)) != nil {
		t.Fatal("unexpected subnet")
	}
	for _, tc := range []struct{ explicit, fallback, remote, want string }{
		{"192.0.2.1", "2001:db8::1", "", "192.0.2.1"}, {"", "2001:db8::1", "", "2001:db8::1"}, {"", "client", "192.0.2.2", "192.0.2.2"},
	} {
		q := new(dns.Msg)
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.remote
		if err := HttpSetEdns0Subnet(httptest.NewRecorder(), r, tc.explicit, tc.fallback, q); err != nil {
			t.Fatal(err)
		}
		if !clientSubnet(q).Address.Equal(net.ParseIP(tc.want)) {
			t.Fatal("subnet precedence lost")
		}
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }
func TestWriteFull(t *testing.T) {
	if !errors.Is(WriteFull(shortWriter{}, []byte("data")), io.ErrShortWrite) {
		t.Fatal("short write ignored")
	}
}

func TestRetries(t *testing.T) {
	calls := 0
	fail := testClient{func(context.Context, *dns.Msg) (*dns.Msg, error) { calls++; return nil, ErrRequest }}
	cli := &RetiesClient{Tries: 3}
	cli.AddClient(fail)
	cli.AddClient(answeringClient())
	q := new(dns.Msg).SetQuestion("example.", dns.TypeA)
	ans, err := cli.Exchange(context.Background(), q)
	if err != nil || len(ans.Answer) != 1 || calls != 1 {
		t.Fatalf("retry: %v calls=%d", err, calls)
	}
	if cli.Url() != fail.Url() {
		t.Fatal("wrong URL")
	}
	cli.clis = []Client{fail}
	calls = 0
	if _, err := cli.Exchange(context.Background(), q); !errors.Is(err, ErrRequest) || calls != 3 {
		t.Fatalf("exhaustion: %v calls=%d", err, calls)
	}
}
