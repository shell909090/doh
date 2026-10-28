package main

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/miekg/dns"
	"github.com/shell909090/doh/drivers"
)

func TestQueryPreparation(t *testing.T) {
	oldFlags, oldTimeout := flag.CommandLine, drivers.Timeout
	t.Cleanup(func() { flag.CommandLine = oldFlags; drivers.Timeout = oldTimeout })
	flag.CommandLine = flag.NewFlagSet("test", flag.ContinueOnError)
	var q Query
	q.Parse()
	aliases := filepath.Join(t.TempDir(), "aliases.json")
	if err := os.WriteFile(aliases, []byte(`{"local":"udp://127.0.0.1:5353"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := flag.CommandLine.Parse([]string{"-alias", aliases, "-resolv", "", "@local", "AAAA", "CH", "example.org"}); err != nil {
		t.Fatal(err)
	}
	q.Prepare()
	if !reflect.DeepEqual(q.URLs, []string{"udp://127.0.0.1:5353"}) || q.QType != "AAAA" || q.QClass != "CH" || !reflect.DeepEqual(q.DNlist, []string{"example.org"}) {
		t.Fatalf("bad query: %+v", q)
	}
	if q.CreateClient().Url() != q.URLs[0] {
		t.Fatal("incorrect client")
	}
	q.TCP = true
	if q.FillURL("127.0.0.1") != "tcp://127.0.0.1" {
		t.Fatal("TCP ignored")
	}
	q.TCP = false
	if q.FillURL("127.0.0.1") != "udp://127.0.0.1" {
		t.Fatal("UDP ignored")
	}
	q.Tries = 2
	if _, ok := q.CreateClient().(*drivers.RetiesClient); !ok {
		t.Fatal("retries ignored")
	}
	q.URLs = nil
	if q.CreateClient() != nil {
		t.Fatal("unexpected client")
	}
}

func TestResolverDefaults(t *testing.T) {
	old := drivers.Timeout
	t.Cleanup(func() { drivers.Timeout = old })
	drivers.Timeout = 0
	path := filepath.Join(t.TempDir(), "resolv.conf")
	if err := os.WriteFile(path, []byte("nameserver 192.0.2.1\noptions timeout:2 attempts:3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	q := Query{ResolvFile: path}
	q.loadResolver()
	if !reflect.DeepEqual(q.URLs, []string{"udp://192.0.2.1"}) || q.Tries != 3 || drivers.Timeout != 2000 {
		t.Fatalf("defaults: %+v timeout=%d", q, drivers.Timeout)
	}
	q.URLs = []string{"tcp://127.0.0.1"}
	q.Tries = 5
	drivers.Timeout = 123
	q.loadResolver()
	if q.URLs[0] != "tcp://127.0.0.1" || q.Tries != 5 || drivers.Timeout != 123 {
		t.Fatal("explicit settings overwritten")
	}
}

func TestNewQuiz(t *testing.T) {
	q := Query{QType: "AAAA", QClass: "CH", NoRecurse: true, CheckingDisabled: true, Subnet: "2001:db8::/64"}
	quiz := q.NewQuiz("example.org")
	if quiz.Question[0] != (dns.Question{Name: "example.org.", Qtype: dns.TypeAAAA, Qclass: dns.ClassCHAOS}) || quiz.RecursionDesired || !quiz.CheckingDisabled || !quiz.IsEdns0().Do() {
		t.Fatalf("bad quiz: %v", quiz)
	}
	ecs := quiz.IsEdns0().Option[0].(*dns.EDNS0_SUBNET)
	if ecs.SourceNetmask != 64 || ecs.Family != 2 {
		t.Fatal("wrong ECS")
	}
	for _, q := range []Query{{QType: "bad"}, {QType: "A", QClass: "bad"}, {QType: "A", Subnet: "bad"}} {
		t.Run(q.QType+q.QClass+q.Subnet, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("invalid query accepted")
				}
			}()
			q.NewQuiz("example.org")
		})
	}
}
