package drivers

import (
	"errors"
	"reflect"
	"testing"

	"github.com/miekg/dns"
)

func TestRecordRoundTrip(t *testing.T) {
	cases := []struct {
		typ  uint16
		data string
	}{
		{dns.TypeA, "192.0.2.1"}, {dns.TypeAAAA, "2001:db8::1"},
		{dns.TypeNS, "ns.example."}, {dns.TypeCNAME, "target.example."},
		{dns.TypeMD, "mail.example."}, {dns.TypeMF, "mail.example."},
		{dns.TypeMB, "mail.example."}, {dns.TypeMG, "group.example."},
		{dns.TypeMR, "mail.example."}, {dns.TypePTR, "host.example."},
		{dns.TypeSOA, "ns.example. hostmaster.example. 1 2 3 4 5"},
		{dns.TypeMX, "10 mail.example."}, {dns.TypeTXT, "hello world"},
		{dns.TypeRP, "mail.example. text.example."},
		{dns.TypeSRV, "10 20 443 host.example."}, {dns.TypeSPF, "v=spf1 -all"},
		{dns.TypeDS, "123 8 2 ABCD"}, {dns.TypeSSHFP, "1 2 ABCD"},
		{dns.TypeNSEC, "next.example. A AAAA"}, {dns.TypeDNSKEY, "256 3 8 AQID"},
		{dns.TypeNSEC3, "1 0 2 2 ABCD 1 AA A AAAA"},
		{dns.TypeNSEC3PARAM, "1 0 2 2 ABCD"},
	}
	for _, tc := range cases {
		t.Run(dns.TypeToString[tc.typ], func(t *testing.T) {
			want := DNSRR{Name: "example.", Type: int32(tc.typ), TTL: 300, Data: tc.data}
			rr, err := want.Translate()
			if err != nil || rr == nil {
				t.Fatalf("Translate: %v, %v", rr, err)
			}
			if rr.Header().Class != dns.ClassINET {
				t.Fatal("wrong record class")
			}
			got := FromRR(rr)
			if !reflect.DeepEqual(*got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestRecordTranslationEdgeCases(t *testing.T) {
	for _, typ := range []uint16{dns.TypeSOA, dns.TypeMX, dns.TypeRP, dns.TypeSRV, dns.TypeDS, dns.TypeSSHFP, dns.TypeRRSIG, dns.TypeDNSKEY, dns.TypeNSEC3, dns.TypeNSEC3PARAM, dns.TypeNULL, dns.TypeHINFO, dns.TypeMINFO} {
		t.Run(dns.TypeToString[typ], func(t *testing.T) {
			rr, err := (&DNSRR{Type: int32(typ), Data: ""}).Translate()
			if err != nil || rr != nil {
				t.Fatalf("incomplete/unsupported record: %v, %v", rr, err)
			}
		})
	}
	if _, err := (&DNSRR{Type: 65535}).Translate(); !errors.Is(err, ErrBadQtype) {
		t.Fatalf("unknown type: %v", err)
	}
	rr, err := (&DNSRR{Type: int32(dns.TypeRRSIG), Data: "A 8 2 300 1000 900 123 example. AQID"}).Translate()
	if err != nil || rr == nil {
		t.Fatalf("RRSIG: %v", err)
	}
	sig := rr.(*dns.RRSIG)
	if sig.TypeCovered != dns.TypeA || sig.KeyTag != 123 || sig.SignerName != "example." {
		t.Fatalf("bad signature: %+v", sig)
	}
	if FromRR(sig).Data != "8 2 300 1000 900 123 example. AQID" {
		t.Fatal("signature formatting changed")
	}
	if ParseUint("bad") != 0 || ParseUint("4294967296") != 4294967295 {
		t.Fatal("invalid number accepted")
	}
}

func TestMessageConversion(t *testing.T) {
	quiz := new(dns.Msg).SetQuestion("example.", dns.TypeA)
	jr := DNSRR{Name: "example.", Type: int32(dns.TypeA), TTL: 60, Data: "192.0.2.1"}
	msg := DNSMsg{RD: true, RA: true, AD: true, CD: true, TC: true, Question: []DNSQuestion{{"example.", int32(dns.TypeA)}}, Answer: []DNSRR{jr}, Authority: []DNSRR{jr}, Additional: []DNSRR{jr}, Edns_client_subnet: "192.0.2.0/24"}
	ans, err := msg.TranslateAnswer(quiz)
	if err != nil {
		t.Fatal(err)
	}
	if ans.Id != quiz.Id || !ans.Response || !ans.RecursionAvailable || !ans.AuthenticatedData || !ans.Truncated || len(ans.Answer) != 1 || len(ans.Ns) != 1 || len(ans.Extra) != 2 {
		t.Fatalf("incorrect response: %v", ans)
	}
	var back DNSMsg
	if err := back.FromAnswer(ans, ans); err != nil {
		t.Fatal(err)
	}
	if back.Edns_client_subnet != msg.Edns_client_subnet || !reflect.DeepEqual(back.Answer, msg.Answer) {
		t.Fatalf("conversion lost data: %+v", back)
	}
	for _, section := range []string{"answer", "authority", "additional"} {
		t.Run(section, func(t *testing.T) {
			invalid := DNSMsg{}
			bad := []DNSRR{{Type: 65535}}
			switch section {
			case "answer":
				invalid.Answer = bad
			case "authority":
				invalid.Authority = bad
			case "additional":
				invalid.Additional = bad
			}
			if _, err := invalid.TranslateAnswer(quiz); !errors.Is(err, ErrBadQtype) {
				t.Fatalf("got %v", err)
			}
		})
	}
	msg.Edns_client_subnet = "invalid"
	if _, err := msg.TranslateAnswer(quiz); !errors.Is(err, ErrParseSubnet) {
		t.Fatalf("got %v", err)
	}
}
