package drivers

import (
	"github.com/miekg/dns"
	"testing"
)

func TestGoogleNumericFields(t *testing.T) {
	for _, tc := range []struct {
		kind  uint16
		data  string
		valid bool
	}{
		{dns.TypeMX, "65535 mail.example.", true},
		{dns.TypeMX, "65536 mail.example.", false},
		{dns.TypeMX, "-1 mail.example.", false},
		{dns.TypeMX, "invalid mail.example.", false},
		{dns.TypeSSHFP, "255 255 AA", true},
		{dns.TypeSSHFP, "1 256 AA", false},
		{dns.TypeSRV, "0 1 65536 example.", false},
		{dns.TypeDS, "1 256 1 AA", false},
		{dns.TypeDNSKEY, "65536 3 1 AA==", false},
		{dns.TypeRRSIG, "A 1 1 4294967296 1 1 1 example. AA==", false},
		{dns.TypeNSEC3, "1 0 65536 0 - 1 AA", false},
		{dns.TypeNSEC3PARAM, "1 256 0 0 -", false},
	} {
		rr, err := (&DNSRR{Type: int32(tc.kind), Data: tc.data}).Translate()
		if tc.valid {
			if err != nil || rr == nil {
				t.Errorf("%s %q: record %v, error %v", dns.TypeToString[tc.kind], tc.data, rr, err)
			}
		} else if err == nil || rr != nil {
			t.Errorf("%s %q: expected rejection, got %v, %v", dns.TypeToString[tc.kind], tc.data, rr, err)
		}
	}
}

func TestDNSPodTTL(t *testing.T) {
	quiz := new(dns.Msg).SetQuestion("example.", dns.TypeA)
	ans := new(dns.Msg)
	if err := appendDnsPodRecords(ans, quiz, "192.0.2.1;192.0.2.2,4294967295"); err != nil {
		t.Fatal(err)
	}
	if len(ans.Answer) != 2 || ans.Answer[0].Header().Ttl != 0 || ans.Answer[1].Header().Ttl != 4294967295 {
		t.Fatalf("unexpected TTLs: %v", ans.Answer)
	}
	for _, value := range []string{"-1", "4294967296", "invalid", ""} {
		if err := appendDnsPodRecords(ans, quiz, "192.0.2.3,1;192.0.2.4,"+value); err == nil {
			t.Errorf("accepted TTL %q", value)
		}
		if len(ans.Answer) != 2 {
			t.Fatalf("partially modified answer for TTL %q", value)
		}
	}
}
